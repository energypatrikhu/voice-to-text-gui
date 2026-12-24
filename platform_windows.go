//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/moutend/go-hook/pkg/keyboard"
	"github.com/moutend/go-hook/pkg/types"
	"github.com/gen2brain/wasapi"
	"golang.org/x/sys/windows"
)

const (
	vkBack = 0x08
	vkTab = 0x09
	vkReturn = 0x0D
	vkShift = 0x10
	vkControl = 0x11
	vkMenu = 0x12
	vkEscape = 0x1B
	vkSpace = 0x20
	vkPrior = 0x21
	vkNext = 0x22
	vkEnd = 0x23
	vkHome = 0x24
	vkLeft = 0x25
	vkUp = 0x26
	vkRight = 0x27
	vkDown = 0x28
	vkInsert = 0x2D
	vkDelete = 0x2E
	vkLWin = 0x5B
	vkRWin = 0x5C
	vkF1 = 0x70
	vkF12 = 0x7B
	vkA = 0x41
	vkZ = 0x5A
	vk0 = 0x30
	vk9 = 0x39
	vkNumpad0 = 0x60
	vkNumpad9 = 0x69
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetWindowTextW = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW = user32.NewProc("GetWindowTextLengthW")
	procSendInput = user32.NewProc("SendInput")
	procVkKeyScanW = user32.NewProc("VkKeyScanW")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
)

type keyboardInput struct {
	Type uint32
	Vk uint16
	Scan uint16
	Flags uint32
	Time uint32
	Extra uintptr
}

type windowsPlatform struct {
	service *DesktopService
	mu sync.Mutex
	cancel context.CancelFunc
	keys chan types.KeyboardEvent
	pressed map[string]bool
	active bool
	recording *wasapi.Stream
	audio []float32
	outputPrefix string
}

func newPlatformRuntime(s *DesktopService) platformRuntime {
	return &windowsPlatform{service:s, pressed:map[string]bool{}}
}

func (p *windowsPlatform) Start() error {
	p.mu.Lock()
	if p.active { p.mu.Unlock(); return nil }
	p.active=true
	p.keys=make(chan types.KeyboardEvent,256)
	ctx,cancel:=context.WithCancel(context.Background())
	p.cancel=cancel
	p.mu.Unlock()

	if err:=keyboard.Install(nil,p.keys); err!=nil { return err }
	go p.keyboardLoop(ctx)
	return nil
}

func (p *windowsPlatform) Close() {
	p.mu.Lock()
	if p.cancel!=nil { p.cancel() }
	p.active=false
	p.mu.Unlock()
	_ = keyboard.Uninstall()
}

func (p *windowsPlatform) keyboardLoop(ctx context.Context) {
	var timer *time.Timer
	for {
		select {
		case <-ctx.Done(): return
		case event:=<-p.keys:
			key:=keyName(event.VKCode)
			down:=event.Message==types.WM_KEYDOWN || event.Message==types.WM_SYSKEYDOWN
			up:=event.Message==types.WM_KEYUP || event.Message==types.WM_SYSKEYUP
			if !down && !up { continue }
			p.mu.Lock()
			p.pressed[key]=down
			pressed:=make(map[string]bool,len(p.pressed))
			for k,v:=range p.pressed { pressed[k]=v }
			active:=p.recording!=nil
			p.mu.Unlock()

			if key=="escape" && down && active {
				p.stopRecording(true)
				continue
			}
			config:=p.service.configSnapshot()
			input:=nestedMap(config,"input")
			matched,prefix:=matchShortcut(input,pressed)
			hold:=boolValue(input["holdToActivate"])
			if hold {
				if matched && !active && down {
					if !p.allowedWindow(config) { continue }
					p.outputPrefix=prefix
					p.startRecording()
				} else if !matched && active && up {
					p.stopRecording(false)
				}
			} else if matched && down {
				if active { p.stopRecording(false) } else if p.allowedWindow(config) {
					p.outputPrefix=prefix
					p.startRecording()
				}
				auto:=nestedMap(input,"autoRelease")
				if boolValue(auto["enabled"]) && p.recording!=nil {
					if timer!=nil { timer.Stop() }
					seconds:=numberValue(auto["releaseTime"],60)
					timer=time.AfterFunc(time.Duration(seconds)*time.Second,func(){p.stopRecording(false)})
				}
			}
		}
	}
}

func (p *windowsPlatform) allowedWindow(config map[string]any) bool {
	allow:=nestedMap(config,"windowAllowList")
	if !boolValue(allow["enabled"]) { return true }
	name:=p.ActiveWindowName()
	windowsList,_:=allow["windows"].([]any)
	for _,item:=range windowsList { if strings.EqualFold(fmt.Sprint(item),name) { return true } }
	return false
}

func matchShortcut(input map[string]any, pressed map[string]bool)(bool,string) {
	shortcuts,_:=input["keyboardShortcuts"].([]any)
	for _,item:=range shortcuts {
		entry:=asMap(item)
		keys,_:=entry["shortcut"].([]any)
		if len(keys)==0 { continue }
		match:=true
		for _,key:=range keys { if !pressed[strings.ToLower(fmt.Sprint(key))] { match=false;break } }
		if match { prefix:="";if entry["outputPrefix"]!=nil { prefix=fmt.Sprint(entry["outputPrefix"]) };return true,prefix }
	}
	return false,""
}

func (p *windowsPlatform) startRecording() {
	p.mu.Lock()
	if p.recording!=nil { p.mu.Unlock();return }
	p.mu.Unlock()
	stream,err:=wasapi.OpenCapture("",wasapi.Config{Rate:16000,Channels:1,Format:wasapi.F32,Buffer:40*time.Millisecond})
	if err!=nil { p.service.log("Microphone open failed: "+err.Error(),"Error",false);return }
	if err:=stream.Start();err!=nil { stream.Close();p.service.log("Microphone start failed: "+err.Error(),"Error",false);return }
	p.mu.Lock()
	p.recording=stream
	p.audio=nil
	p.mu.Unlock()
	p.service.emitElectron("log",map[string]any{"type":"Normal","severity":"Info","textArray":[]any{"Speech recognition started"},"timestamp":time.Now().UnixMilli()})
	go p.captureLoop(stream)
}

func (p *windowsPlatform) captureLoop(stream *wasapi.Stream) {
	buf:=make([]byte,16000*4/10)
	for {
		n,err:=stream.Read(buf)
		if err!=nil { return }
		p.mu.Lock()
		if p.recording!=stream { p.mu.Unlock();return }
		for i:=0;i+3<n;i+=4 { p.audio=append(p.audio,mathFloat32(binary.LittleEndian.Uint32(buf[i:i+4]))) }
		p.mu.Unlock()
	}
}

func mathFloat32(bits uint32) float32 { return *(*float32)(unsafe.Pointer(&bits)) }

func (p *windowsPlatform) stopRecording(cancel bool) {
	p.mu.Lock()
	stream:=p.recording
	p.recording=nil
	audio:=append([]float32(nil),p.audio...)
	p.audio=nil
	prefix:=p.outputPrefix
	p.mu.Unlock()
	if stream==nil { return }
	_ = stream.Stop()
	_ = stream.Close()
	if cancel { p.service.log("Speech output cancelled","Info",false);return }
	go p.transcribe(audio,prefix)
}

func (p *windowsPlatform) transcribe(audio []float32,prefix string) {
	if len(audio)<4000 { p.service.log("Recording too short","Warning",true);return }
	root:=filepath.Join(p.service.dataDir,"speech")
	if err:=os.MkdirAll(filepath.Join(root,"models"),0o755);err!=nil { p.service.log("Speech folder creation failed: "+err.Error(),"Error",false);return }
	bin:=os.Getenv("VOICE_TO_TEXT_WHISPER_BIN")
	if bin=="" { bin=filepath.Join(root,"whisper-cli.exe") }
	config:=p.service.configSnapshot()
	lang:=stringValue(nestedMap(config,"speechRecognition")["language"])
	model:=os.Getenv("VOICE_TO_TEXT_WHISPER_MODEL_HU")
	if strings.HasPrefix(lang,"en") { model=os.Getenv("VOICE_TO_TEXT_WHISPER_MODEL_EN") }
	if model=="" {
		name:="ggml-pusmogo-hu-q5_0.bin"
		if strings.HasPrefix(lang,"en") { name="ggml-large-v3-turbo-q5_0.bin" }
		model=filepath.Join(root,"models",name)
	}
	if _,err:=os.Stat(bin);err!=nil { p.service.log("whisper-cli.exe missing: "+bin,"Error",false);return }
	if _,err:=os.Stat(model);err!=nil { p.service.log("Whisper model missing: "+model,"Error",false);return }

	wav:=filepath.Join(root,"speech","recording.wav")
	if err:=writeWAV(wav,audio,16000);err!=nil { p.service.log(err.Error(),"Error",false);return }
	defer os.Remove(wav)
	ctx,cancel:=context.WithTimeout(context.Background(),2*time.Minute)
	defer cancel()
	args:=[]string{"-m",model,"-f",wav,"-l",strings.Split(lang,"-")[0],"--no-timestamps","-nt"}
	cmd:=exec.CommandContext(ctx,bin,args...)
	var stdout,stderr bytes.Buffer
	cmd.Stdout=&stdout;cmd.Stderr=&stderr
	if err:=cmd.Run();err!=nil { p.service.log("Whisper failed: "+err.Error()+" "+stderr.String(),"Error",false);return }
	text:=strings.TrimSpace(stdout.String())
	text=strings.TrimSpace(strings.TrimPrefix(text,"[BLANK_AUDIO]"))
	if text!="" { p.service.processTranscript(text,prefix) }
}

func writeWAV(path string,samples []float32,rate int) error {
	f,err:=os.Create(path);if err!=nil{return err};defer f.Close()
	dataSize:=uint32(len(samples)*2)
	header:=make([]byte,44)
	copy(header[0:4],"RIFF");binary.LittleEndian.PutUint32(header[4:8],36+dataSize);copy(header[8:12],"WAVE")
	copy(header[12:16],"fmt ");binary.LittleEndian.PutUint32(header[16:20],16)
	binary.LittleEndian.PutUint16(header[20:22],1);binary.LittleEndian.PutUint16(header[22:24],1)
	binary.LittleEndian.PutUint32(header[24:28],uint32(rate));binary.LittleEndian.PutUint32(header[28:32],uint32(rate*2))
	binary.LittleEndian.PutUint16(header[32:34],2);binary.LittleEndian.PutUint16(header[34:36],16)
	copy(header[36:40],"data");binary.LittleEndian.PutUint32(header[40:44],dataSize)
	if _,err=f.Write(header);err!=nil{return err}
	for _,sample:=range samples {
		v:=int16(max(-1,min(1,float64(sample)))*32767)
		if err:=binary.Write(f,binary.LittleEndian,v);err!=nil{return err}
	}
	return nil
}

func (p *windowsPlatform) TypeText(text string,delay time.Duration) error {
	for _,r:=range text {
		var inputs []keyboardInput
		if r<=0xFFFF {
			vk,_,_:=procVkKeyScanW.Call(uintptr(r))
			if int16(vk)==-1 { return fmt.Errorf("character %q cannot be mapped to current keyboard layout",r) }
			mod:=byte(vk>>8);code:=uint16(vk)
			if mod&1!=0 { inputs=append(inputs,keyInput(vkShift,true)) }
			if mod&2!=0 { inputs=append(inputs,keyInput(vkControl,true)) }
			if mod&4!=0 { inputs=append(inputs,keyInput(vkMenu,true)) }
			inputs=append(inputs,keyInput(code,true),keyInput(code,false))
			if mod&4!=0 { inputs=append(inputs,keyInput(vkMenu,false)) }
			if mod&2!=0 { inputs=append(inputs,keyInput(vkControl,false)) }
			if mod&1!=0 { inputs=append(inputs,keyInput(vkShift,false)) }
		} else { return fmt.Errorf("non-BMP character %U is not supported by SendInput text injection",r) }
		if err:=sendKeyboardInputs(inputs);err!=nil{return err}
		if delay>0 { time.Sleep(delay) }
	}
	return nil
}

func keyInput(vk uint16,down bool) keyboardInput {
	flags:=uint32(0);if !down { flags=2 }
	return keyboardInput{Type:1,Vk:vk,Flags:flags}
}

func (p *windowsPlatform) SendKey(key string) error {
	vk,ok:=map[string]uint16{
		"enter":vkReturn,"f8":vkF1+7,"escape":vkEscape,"space":vkSpace,
		"tab":vkTab,"backspace":vkBack,"delete":vkDelete,"insert":vkInsert,
		"home":vkHome,"end":vkEnd,"pageup":vkPrior,"pagedown":vkNext,
		"left":vkLeft,"right":vkRight,"up":vkUp,"down":vkDown,
	}[strings.ToLower(key)]
	if !ok && len(key)==1 { vk=uint16(strings.ToUpper(key)[0]);ok=true }
	if !ok { return fmt.Errorf("unsupported key %q",key) }
	return sendKeyboardInputs([]keyboardInput{keyInput(vk,true),keyInput(vk,false)})
}

type winInput struct {
	Type uint32
	_ uint32
	Data [32]byte
}

func sendKeyboardInputs(inputs []keyboardInput) error {
	for _,input:=range inputs {
		var native winInput
		native.Type=1
		binary.LittleEndian.PutUint16(native.Data[0:2],input.Vk)
		binary.LittleEndian.PutUint16(native.Data[2:4],input.Scan)
		binary.LittleEndian.PutUint32(native.Data[4:8],input.Flags)
		binary.LittleEndian.PutUint32(native.Data[8:12],input.Time)
		binary.LittleEndian.PutUint64(native.Data[16:24],uint64(input.Extra))
		sent,_,_:=procSendInput.Call(1,uintptr(unsafe.Pointer(&native)),unsafe.Sizeof(native))
		if sent!=1 { return syscall.GetLastError() }
	}
	return nil
}

func (p *windowsPlatform) Speak(text string) error {
	config:=p.service.configSnapshot()
	language:=languageFromConfig(config)
	root:=filepath.Join(p.service.dataDir,"speech")
	if err:=os.MkdirAll(root,0o755);err!=nil { return err }
	bin:=os.Getenv("VOICE_TO_TEXT_TTS_BIN")
	if bin=="" { bin=filepath.Join(root,"sherpa-onnx-non-streaming-tts-x64.exe") }
	voice:="hu_HU-berta-medium"
	if language=="en" { voice="en_US-libritts_r-medium" }
	model:=os.Getenv("VOICE_TO_TEXT_TTS_MODEL_HU")
	tokens:=os.Getenv("VOICE_TO_TEXT_TTS_TOKENS_HU")
	data:=os.Getenv("VOICE_TO_TEXT_TTS_DATA_HU")
	if language=="en" {
		model=os.Getenv("VOICE_TO_TEXT_TTS_MODEL_EN");tokens=os.Getenv("VOICE_TO_TEXT_TTS_TOKENS_EN");data=os.Getenv("VOICE_TO_TEXT_TTS_DATA_EN")
	}
	if model=="" { model=filepath.Join(root,"voices",voice,voice+".onnx") }
	if tokens=="" { tokens=filepath.Join(root,"voices",voice,"tokens.txt") }
	if data=="" { data=filepath.Join(root,"voices",voice,"espeak-ng-data") }
	if _,err:=os.Stat(bin);err!=nil { return fmt.Errorf("Sherpa-ONNX TTS executable missing: %s",bin) }
	if _,err:=os.Stat(model);err!=nil { return fmt.Errorf("TTS voice model missing: %s",model) }
	out:=filepath.Join(root,"feedback.wav")
	cmd:=exec.Command(bin,"--vits-model",model,"--vits-tokens",tokens,"--vits-data-dir",data,"--output-wav",out,"--sid","0","--num-threads",fmt.Sprint(max(1,runtime.NumCPU()/2)),"--text",text)
	var stderr bytes.Buffer;cmd.Stderr=&stderr
	if err:=cmd.Run();err!=nil { return fmt.Errorf("Sherpa-ONNX TTS: %w: %s",err,stderr.String()) }
	defer os.Remove(out)
	return playWAV(out,numberValue(nestedMap(nestedMap(config,"feedback"),"speech")["volume"],0.5))
}

func (p *windowsPlatform) ActiveWindowName() string {
	hwnd,_,_:=procGetForegroundWindow.Call()
	if hwnd==0{return ""}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd,uintptr(unsafe.Pointer(&pid)))
	process,err:=windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION,false,pid)
	if err==nil {
		defer windows.CloseHandle(process)
		buf:=make([]uint16,32768)
		size:=uint32(len(buf))
		if windows.QueryFullProcessImageName(process,0,&buf[0],&size)==nil {
			return filepath.Base(windows.UTF16ToString(buf[:size]))
		}
	}
	length,_,_:=procGetWindowTextLengthW.Call(hwnd)
	if length==0{return ""}
	buf:=make([]uint16,length+1)
	procGetWindowTextW.Call(hwnd,uintptr(unsafe.Pointer(&buf[0])),uintptr(len(buf)))
	return windows.UTF16ToString(buf)
}

func keyName(vk types.VKCode) string {
	switch uint32(vk) {
	case vkControl: return "ctrl"
	case vkShift: return "shift"
	case vkMenu: return "alt"
	case vkLWin,vkRWin: return "win"
	case vkReturn: return "enter"
	case vkEscape: return "escape"
	case vkSpace: return "space"
	case vkBack: return "backspace"
	case vkTab: return "tab"
	case vkPrior: return "pageUp"
	case vkNext: return "pageDown"
	case vkHome: return "home"
	case vkEnd: return "end"
	case vkLeft: return "arrowLeft"
	case vkRight: return "arrowRight"
	case vkUp: return "arrowUp"
	case vkDown: return "arrowDown"
	case vkDelete: return "delete"
	case vkInsert: return "insert"
	}
	if vk>=vkA && vk<=vkZ { return strings.ToLower(string(rune('A'+uint32(vk-vkA)))) }
	if vk>=vk0 && vk<=vk9 { return string(rune('0'+uint32(vk-vk0))) }
	if vk>=vkNumpad0 && vk<=vkNumpad9 { return "numpad"+string(rune('0'+uint32(vk-vkNumpad0))) }
	if vk>=vkF1 && vk<=vkF12 { return fmt.Sprintf("f%d",uint32(vk-vkF1)+1) }
	return fmt.Sprintf("unknown[%d]",vk)
}

func playWAV(path string, volume float64) error {
	data,err:=os.ReadFile(path)
	if err!=nil{return err}
	if len(data)<44 || string(data[:4])!="RIFF" || string(data[8:12])!="WAVE" {
		return fmt.Errorf("unsupported TTS WAV output")
	}
	channels:=int(binary.LittleEndian.Uint16(data[22:24]))
	rate:=int(binary.LittleEndian.Uint32(data[24:28]))
	bits:=int(binary.LittleEndian.Uint16(data[34:36]))
	if channels<1 || channels>2 || bits!=16 || string(data[36:40])!="data" {
		return fmt.Errorf("expected 16-bit PCM WAV from Sherpa-ONNX")
	}
	pcm:=append([]byte(nil),data[44:]...)
	for i:=0;i+1<len(pcm);i+=2 {
		sample:=int16(binary.LittleEndian.Uint16(pcm[i:i+2]))
		scaled:=int16(float64(sample)*max(0,min(1,volume)))
		binary.LittleEndian.PutUint16(pcm[i:i+2],uint16(scaled))
	}
	stream,err:=wasapi.OpenPlayback("",wasapi.Config{Rate:rate,Channels:channels,Format:wasapi.S16})
	if err!=nil{return err}
	defer stream.Close()
	if _,err:=stream.Write(pcm);err!=nil{return err}
	return stream.Drain()
}
