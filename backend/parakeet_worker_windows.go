//go:build windows

package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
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
	Type       string  `json:"type"`
	Message    string  `json:"message"`
	ID         int64   `json:"id"`
	Text       string  `json:"text"`
	FeatureMS  float64 `json:"featureMs"`
	EncoderMS  float64 `json:"encoderMs"`
	DecoderMS  float64 `json:"decoderMs"`
	Precision  string  `json:"precision"`
	Threads    int     `json:"threads"`
	Downloaded int64   `json:"downloadedBytes"`
	Total      *int64  `json:"totalBytes"`
	Fraction   float64 `json:"fraction"`
}

type parakeetWorker struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	messages  chan parakeetWorkerMessage
	done      chan struct{}
	exitMu    sync.Mutex
	exitErr   error
	requestMu sync.Mutex
	nextID    int64
}

func (w *parakeetWorker) processError() error {
	w.exitMu.Lock()
	defer w.exitMu.Unlock()
	return w.exitErr
}

func extractParakeetWorker(destination string) (string, error) {
	if len(bundledParakeetWorker) < 22 {
		return "", errors.New("bundled Parakeet worker archive is missing; publish backend/parakeet-worker and rebuild parakeet-worker.zip")
	}
	reader, err := zip.NewReader(bytes.NewReader(bundledParakeetWorker), int64(len(bundledParakeetWorker)))
	if err != nil {
		return "", fmt.Errorf("open bundled Parakeet worker: %w", err)
	}
	root, err := filepath.Abs(destination)
	if err != nil {
		return "", err
	}
	for _, file := range reader.File {
		name := filepath.Clean(filepath.FromSlash(file.Name))
		if name == "." || filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("unsafe worker archive path %q", file.Name)
		}
		target := filepath.Join(root, name)
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o700); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return "", err
		}
		input, err := file.Open()
		if err != nil {
			return "", err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
		if err != nil {
			_ = input.Close()
			return "", err
		}
		_, copyErr := io.Copy(output, input)
		closeOutputErr, closeInputErr := output.Close(), input.Close()
		if err := errors.Join(copyErr, closeOutputErr, closeInputErr); err != nil {
			return "", err
		}
	}
	executable := filepath.Join(root, "Parakeet.Worker.exe")
	if info, err := os.Stat(executable); err != nil || !info.Mode().IsRegular() {
		return "", errors.New("Parakeet.Worker.exe is missing from the embedded archive")
	}
	return executable, nil
}

func (p *windowsPlatform) clearParakeetWorker(worker *parakeetWorker) {
	p.asrMu.Lock()
	if p.parakeet == worker {
		p.parakeet = nil
	}
	p.asrMu.Unlock()
}

func (p *windowsPlatform) ensureParakeetWorker() error {
	p.asrStartMu.Lock()
	defer p.asrStartMu.Unlock()

	p.asrMu.Lock()
	if p.speechClosed.Load() {
		p.asrMu.Unlock()
		return errors.New("speech runtime is shutting down")
	}
	if current := p.parakeet; current != nil {
		select {
		case <-current.done:
			p.parakeet = nil
			p.service.log("Parakeet worker exited: "+fmt.Sprint(current.processError()), "Warning", false)
		default:
			p.asrMu.Unlock()
			return nil
		}
	}
	p.asrMu.Unlock()

	root := filepath.Join(p.service.dataDir, "runtime", "parakeet-worker")
	executable, err := extractParakeetWorker(root)
	if err != nil {
		return err
	}
	modelPath := filepath.Join(p.service.dataDir, "speech", "models", "parakeet-tdt-0.6b-v3.nemo")
	if err := os.MkdirAll(filepath.Dir(modelPath), 0o700); err != nil {
		return err
	}
	logPath := filepath.Join(p.service.dataDir, "speech", "parakeet-worker.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return err
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	cmd := exec.Command(executable, modelPath)
	cmd.Dir = root
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = logFile.Close()
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		_ = logFile.Close()
		return err
	}
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = logFile.Close()
		return fmt.Errorf("start Parakeet worker: %w", err)
	}

	worker := &parakeetWorker{
		cmd: cmd, stdin: stdin,
		messages: make(chan parakeetWorkerMessage, 64),
		done: make(chan struct{}),
	}
	go func() {
		defer close(worker.messages)
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			var message parakeetWorkerMessage
			if json.Unmarshal(scanner.Bytes(), &message) == nil {
				worker.messages <- message
			}
		}
	}()
	go func() {
		err := cmd.Wait()
		_ = logFile.Close()
		worker.exitMu.Lock()
		worker.exitErr = err
		worker.exitMu.Unlock()
		close(worker.done)
	}()

	p.asrMu.Lock()
	if p.speechClosed.Load() {
		p.asrMu.Unlock()
		_ = cmd.Process.Kill()
		return errors.New("speech runtime is shutting down")
	}
	p.parakeet = worker
	p.asrMu.Unlock()

	p.service.log("Parakeet worker started; downloading/verifying model if needed", "Info", false)
	timer := time.NewTimer(45 * time.Minute)
	defer timer.Stop()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	lastPercent := -1

	for {
		select {
		case message, ok := <-worker.messages:
			if !ok {
				p.clearParakeetWorker(worker)
				return fmt.Errorf("Parakeet worker stopped before model initialization; see %s", logPath)
			}
			switch message.Type {
			case "status":
				if message.Message != "" {
					p.service.log("Speech assets: "+message.Message, "Info", false)
				}
			case "download":
				percent := int(message.Fraction * 100)
				if percent != lastPercent {
					lastPercent = percent
					if message.Total != nil && *message.Total > 0 {
						p.service.log(fmt.Sprintf("Speech assets: Parakeet model download %d%% (%.2f / %.2f GiB)", percent, float64(message.Downloaded)/(1<<30), float64(*message.Total)/(1<<30)), "Info", false)
					}
				}
			case "ready":
				p.service.log(fmt.Sprintf("Speech recognition ready (engine=Parakeet TDT v3, backend=CPU, precision=%s, threads=%d)", message.Precision, message.Threads), "Info", false)
				return nil
			case "error":
				p.clearParakeetWorker(worker)
				return fmt.Errorf("Parakeet initialization failed: %s", message.Message)
			}
		case <-worker.done:
			p.clearParakeetWorker(worker)
			return fmt.Errorf("Parakeet worker exited during initialization: %v; see %s", worker.processError(), logPath)
		case <-ticker.C:
			if p.speechClosed.Load() {
				_ = cmd.Process.Kill()
				p.clearParakeetWorker(worker)
				return errors.New("speech runtime is shutting down")
			}
		case <-timer.C:
			_ = cmd.Process.Kill()
			p.clearParakeetWorker(worker)
			return fmt.Errorf("timed out waiting for Parakeet model initialization; see %s", logPath)
		}
	}
}

func (p *windowsPlatform) transcribeWithParakeet(wavPath string) (string, error) {
	if err := p.ensureParakeetWorker(); err != nil {
		return "", err
	}
	p.asrMu.Lock()
	worker := p.parakeet
	p.asrMu.Unlock()
	if worker == nil {
		return "", errors.New("Parakeet worker is not running")
	}

	worker.requestMu.Lock()
	defer worker.requestMu.Unlock()
	select {
	case <-worker.done:
		return "", fmt.Errorf("Parakeet worker exited: %v", worker.processError())
	default:
	}
	worker.nextID++
	id := worker.nextID
	request, err := json.Marshal(map[string]any{"id": id, "wavPath": wavPath})
	if err != nil {
		return "", err
	}
	if _, err := worker.stdin.Write(append(request, '\n')); err != nil {
		return "", fmt.Errorf("send recording to Parakeet: %w", err)
	}

	timer := time.NewTimer(3 * time.Minute)
	defer timer.Stop()
	for {
		select {
		case message, ok := <-worker.messages:
			if !ok {
				return "", errors.New("Parakeet worker closed its output")
			}
			if message.Type == "requestError" {
				return "", fmt.Errorf("Parakeet inference failed: %s", message.Message)
			}
			if message.Type == "result" && message.ID == id {
				p.service.log(fmt.Sprintf("Parakeet inference: features %.0fms, encoder %.0fms, decoder %.0fms, precision=%s", message.FeatureMS, message.EncoderMS, message.DecoderMS, message.Precision), "Info", false)
				return strings.TrimSpace(message.Text), nil
			}
		case <-worker.done:
			return "", fmt.Errorf("Parakeet worker exited: %v", worker.processError())
		case <-timer.C:
			return "", errors.New("Parakeet transcription timed out after 3 minutes")
		}
	}
}

func (p *windowsPlatform) closeParakeetWorker() {
	p.asrMu.Lock()
	worker := p.parakeet
	p.parakeet = nil
	p.asrMu.Unlock()
	if worker == nil {
		return
	}
	_ = worker.stdin.Close()
	select {
	case <-worker.done:
	case <-time.After(5 * time.Second):
		_ = worker.cmd.Process.Kill()
	}
}
