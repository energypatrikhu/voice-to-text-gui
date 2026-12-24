//go:build windows

package main

import (
 "archive/zip"
 "bufio"
 "bytes"
 "encoding/json"
 _ "embed"
 "errors"
 "fmt"
 "io"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "sync"
 "time"
)

//go:embed resources/native/windows/amd64/parakeet-worker.zip
var bundledParakeetWorker []byte

type parakeetWorkerMessage struct {
 Type string `json:"type"`
 Message string `json:"message"`
 ID int64 `json:"id"`
 Text string `json:"text"`
 FeatureMS float64 `json:"featureMs"`
 EncoderMS float64 `json:"encoderMs"`
 DecoderMS float64 `json:"decoderMs"`
 Precision string `json:"precision"`
 Threads int `json:"threads"`
 Downloaded int64 `json:"downloadedBytes"`
 Total *int64 `json:"totalBytes"`
 Fraction float64 `json:"fraction"`
}
type parakeetWorker struct {
 cmd *exec.Cmd
 stdin io.WriteCloser
 messages chan parakeetWorkerMessage
 done chan error
 writeMu sync.Mutex
 nextID int64
}

func extractParakeetWorker(destination string) (string,error) {
 if len(bundledParakeetWorker)<22 { return "",errors.New("bundled Parakeet worker archive is missing; publish backend/parakeet-worker and rebuild parakeet-worker.zip") }
 reader,err:=zip.NewReader(bytes.NewReader(bundledParakeetWorker),int64(len(bundledParakeetWorker))); if err!=nil{return "",err}
 root,err:=filepath.Abs(destination); if err!=nil{return "",err}
 for _,file:=range reader.File {
  name:=filepath.Clean(filepath.FromSlash(file.Name))
  if name=="."||filepath.IsAbs(name)||name==".."||strings.HasPrefix(name,".."+string(filepath.Separator)){return "",fmt.Errorf("unsafe worker archive path %q",file.Name)}
  target:=filepath.Join(root,name)
  if file.FileInfo().IsDir(){if err:=os.MkdirAll(target,0700);err!=nil{return "",err};continue}
  if err:=os.MkdirAll(filepath.Dir(target),0700);err!=nil{return "",err}
  in,err:=file.Open();if err!=nil{return "",err}
  out,err:=os.OpenFile(target,os.O_CREATE|os.O_TRUNC|os.O_WRONLY,0700);if err!=nil{_ = in.Close();return "",err}
  _,e1:=io.Copy(out,in);e2,e3:=out.Close(),in.Close();if err:=errors.Join(e1,e2,e3);err!=nil{return "",err}
 }
 exe:=filepath.Join(root,"Parakeet.Worker.exe")
 if info,err:=os.Stat(exe);err!=nil||!info.Mode().IsRegular(){return "",errors.New("Parakeet.Worker.exe is missing from embedded archive")}
 return exe,nil
}

func (p *windowsPlatform) ensureParakeetWorker() error {
 p.asrMu.Lock();defer p.asrMu.Unlock()
 if p.speechClosed.Load(){return errors.New("speech runtime is shutting down")}
 if p.parakeet!=nil {select{case err:=<-p.parakeet.done:p.service.log("Parakeet worker exited: "+fmt.Sprint(err),"Warning",false);p.parakeet=nil;default:return nil}}
 root:=filepath.Join(p.service.dataDir,"runtime","parakeet-worker")
 exe,err:=extractParakeetWorker(root);if err!=nil{return err}
 model:=filepath.Join(p.service.dataDir,"speech","models","parakeet-tdt-0.6b-v3.nemo")
 if err:=os.MkdirAll(filepath.Dir(model),0700);err!=nil{return err}
 logPath:=filepath.Join(p.service.dataDir,"speech","parakeet-worker.log")
 if err:=os.MkdirAll(filepath.Dir(logPath),0700);err!=nil{return err}
 logFile,err:=os.OpenFile(logPath,os.O_CREATE|os.O_TRUNC|os.O_WRONLY,0600);if err!=nil{return err}
 cmd:=exec.Command(exe,model);cmd.Dir=root
 stdin,err:=cmd.StdinPipe();if err!=nil{_ = logFile.Close();return err}
 stdout,err:=cmd.StdoutPipe();if err!=nil{_ = stdin.Close();_ = logFile.Close();return err}
 cmd.Stderr=logFile
 if err:=cmd.Start();err!=nil{_ = stdin.Close();_ = logFile.Close();return err}
 w:=&parakeetWorker{cmd:cmd,stdin:stdin,messages:make(chan parakeetWorkerMessage,64),done:make(chan error,1)}
 go func(){defer close(w.messages);scan:=bufio.NewScanner(stdout);scan.Buffer(make([]byte,64*1024),4*1024*1024);for scan.Scan(){var m parakeetWorkerMessage;if json.Unmarshal(scan.Bytes(),&m)==nil{w.messages<-m}}}()
 go func(){e:=cmd.Wait();_ = logFile.Close();w.done<-e;close(w.done)}()
 p.parakeet=w
 p.service.log("Parakeet worker started; downloading/verifying model if needed","Info",false)
 timer:=time.NewTimer(45*time.Minute);defer timer.Stop();last:=-1
 for {select{
 case m,ok:=<-w.messages:
  if !ok{return fmt.Errorf("Parakeet worker stopped before model initialization; see %s",logPath)}
  switch m.Type {
  case "status":if m.Message!=""{p.service.log("Speech assets: "+m.Message,"Info",false)}
  case "download":
   percent:=int(m.Fraction*100);if percent!=last{last=percent;if m.Total!=nil&&*m.Total>0{p.service.log(fmt.Sprintf("Speech assets: Parakeet model download %d%% (%.2f / %.2f GiB)",percent,float64(m.Downloaded)/(1<<30),float64(*m.Total)/(1<<30)),"Info",false)}}
  case "ready":p.service.log(fmt.Sprintf("Speech recognition ready (engine=Parakeet TDT v3, backend=CPU, precision=%s, threads=%d)",m.Precision,m.Threads),"Info",false);return nil
  case "error":p.parakeet=nil;return fmt.Errorf("Parakeet initialization failed: %s",m.Message)
  }
 case e:=<-w.done:p.parakeet=nil;return fmt.Errorf("Parakeet worker exited during initialization: %v; see %s",e,logPath)
 case <-timer.C:_ = cmd.Process.Kill();p.parakeet=nil;return fmt.Errorf("timed out waiting for Parakeet model initialization; see %s",logPath)
 }}
}

func (p *windowsPlatform) transcribeWithParakeet(wav string)(string,error){
 if err:=p.ensureParakeetWorker();err!=nil{return "",err}
 p.asrMu.Lock();defer p.asrMu.Unlock()
 w:=p.parakeet;if w==nil{return "",errors.New("Parakeet worker is not running")}
 w.nextID++;id:=w.nextID
 payload,err:=json.Marshal(map[string]any{"id":id,"wavPath":wav});if err!=nil{return "",err}
 w.writeMu.Lock();_,err=w.stdin.Write(append(payload,'\n'));w.writeMu.Unlock();if err!=nil{return "",err}
 timer:=time.NewTimer(3*time.Minute);defer timer.Stop()
 for{select{
 case m,ok:=<-w.messages:if !ok{return "",errors.New("Parakeet worker closed output")};if m.Type=="requestError"{return "",fmt.Errorf("Parakeet inference failed: %s",m.Message)};if m.Type=="result"&&m.ID==id{p.service.log(fmt.Sprintf("Parakeet inference: features %.0fms, encoder %.0fms, decoder %.0fms, precision=%s",m.FeatureMS,m.EncoderMS,m.DecoderMS,m.Precision),"Info",false);return strings.TrimSpace(m.Text),nil}
 case e:=<-w.done:p.parakeet=nil;return "",fmt.Errorf("Parakeet worker exited: %v",e)
 case <-timer.C:return "",errors.New("Parakeet transcription timed out after 3 minutes")
 }}
}
func(p *windowsPlatform)closeParakeetWorker(){
 p.asrMu.Lock();defer p.asrMu.Unlock();if p.parakeet==nil{return}
 _=p.parakeet.stdin.Close()
 select{case <-p.parakeet.done:case <-time.After(5*time.Second):_=p.parakeet.cmd.Process.Kill()}
 p.parakeet=nil
}
