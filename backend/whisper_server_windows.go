//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func whisperServerThreadCount() int {
	if configured := strings.TrimSpace(os.Getenv("VOICE_TO_TEXT_WHISPER_THREADS")); configured != "" {
		if threads, err := strconv.Atoi(configured); err == nil && threads > 0 && threads <= 256 {
			return threads
		}
	}
	// whisper.cpp's server default is four threads. Using every logical
	// processor can oversubscribe memory bandwidth and make short clips slower.
	return min(4, max(1, runtime.NumCPU()))
}

func (p *windowsPlatform) ensureWhisperServer(language string) error {
	explicitServer := os.Getenv("VOICE_TO_TEXT_WHISPER_SERVER")
	if explicitServer == "" {
		explicitServer = os.Getenv("VOICE_TO_TEXT_WHISPER_BIN")
	}
	runtimeSpec := preferredWhisperRuntime()
	if explicitServer != "" {
		// A caller-supplied server does not benefit from downloading the bundled
		// CUDA executable and its dependencies.
		runtimeSpec = whisperBLASRuntime
	}
	server, model, err := ensureWhisperAssetsWithRuntime(p.service.dataDir, language, func(message string) {
		p.service.log("Speech assets: "+message, "Info", false)
	}, runtimeSpec)
	if err != nil && runtimeSpec.accelerated && explicitServer == "" {
		p.service.log("NVIDIA CUDA Whisper runtime could not be prepared; using OpenBLAS CPU runtime: "+err.Error(), "Warning", false)
		preferWhisperCPUForSession()
		runtimeSpec = whisperBLASRuntime
		server, model, err = ensureWhisperAssetsWithRuntime(p.service.dataDir, language, func(message string) {
			p.service.log("Speech assets: "+message, "Info", false)
		}, runtimeSpec)
	}
	if err != nil {
		return fmt.Errorf("speech recognition assets unavailable: %w", err)
	}

	if explicitServer != "" {
		server = explicitServer
	}
	if strings.HasPrefix(strings.ToLower(language), "en") {
		if override := os.Getenv("VOICE_TO_TEXT_WHISPER_MODEL_EN"); override != "" {
			model = override
		}
	} else if override := os.Getenv("VOICE_TO_TEXT_WHISPER_MODEL_HU"); override != "" {
		model = override
	}

	if err := p.startWhisperServer(server, model, language); err == nil {
		return nil
	} else if !runtimeSpec.accelerated || explicitServer != "" {
		return err
	} else {
		p.service.log("NVIDIA CUDA Whisper runtime failed; falling back to OpenBLAS CPU runtime: "+err.Error(), "Warning", false)
		preferWhisperCPUForSession()
	}

	cpuServer, cpuModel, err := ensureWhisperAssetsWithRuntime(p.service.dataDir, language, func(message string) {
		p.service.log("Speech assets: "+message, "Info", false)
	}, whisperBLASRuntime)
	if err != nil {
		return fmt.Errorf("CUDA failed and CPU fallback could not be prepared: %w", err)
	}
	if strings.HasPrefix(strings.ToLower(language), "en") {
		if override := os.Getenv("VOICE_TO_TEXT_WHISPER_MODEL_EN"); override != "" {
			cpuModel = override
		}
	} else if override := os.Getenv("VOICE_TO_TEXT_WHISPER_MODEL_HU"); override != "" {
		cpuModel = override
	}
	return p.startWhisperServer(cpuServer, cpuModel, language)
}

func (p *windowsPlatform) startWhisperServer(server, model, language string) error {
	if _, err := os.Stat(server); err != nil {
		return fmt.Errorf("whisper-server.exe missing: %s", server)
	}
	if _, err := os.Stat(model); err != nil {
		return fmt.Errorf("Whisper model missing: %s", model)
	}
	if p.speechClosed.Load() {
		return fmt.Errorf("speech runtime is shutting down")
	}

	p.asrMu.Lock()
	defer p.asrMu.Unlock()

	if p.whisperModel == model && p.whisperServer == server && p.whisperCmd != nil {
		select {
		case processErr := <-p.whisperDone:
			p.whisperCmd = nil
			p.whisperDone = nil
			p.whisperURL = ""
			p.whisperModel = ""
			p.whisperServer = ""
			if processErr != nil {
				p.service.log("Whisper server exited: "+processErr.Error(), "Warning", false)
			}
		default:
			return nil
		}
	}
	p.stopWhisperServerLocked()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("reserve local Whisper port: %w", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()

	root := filepath.Dir(server)
	logPath := filepath.Join(p.service.dataDir, "speech", "whisper-server.log")
	_ = os.MkdirAll(filepath.Dir(logPath), 0o700)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open Whisper server log: %w", err)
	}

	lang := strings.SplitN(strings.ToLower(language), "-", 2)[0]
	if lang == "" {
		lang = "hu"
	}
	threads := whisperServerThreadCount()
	args := []string{
		"-m", model,
		"-l", lang,
		"-t", strconv.Itoa(threads),
		"-bo", "1",
		"-bs", "1",
		"-nf",
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(port),
	}
	command := exec.Command(server, args...)
	command.Dir = root
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	command.Stdout = logFile
	command.Stderr = logFile
	if err := command.Start(); err != nil {
		_ = logFile.Close()
		return fmt.Errorf("start whisper-server.exe: %w", err)
	}
	_ = logFile.Close()

	done := make(chan error, 1)
	p.whisperCmd = command
	p.whisperDone = done
	p.whisperURL = "http://127.0.0.1:" + strconv.Itoa(port)
	p.whisperModel = model
	p.whisperServer = server
	go func() {
		done <- command.Wait()
	}()

	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		if p.speechClosed.Load() {
			p.stopWhisperServerLocked()
			return fmt.Errorf("speech runtime is shutting down")
		}
		select {
		case processErr := <-done:
			p.whisperCmd = nil
			p.whisperDone = nil
			p.whisperURL = ""
			p.whisperModel = ""
			p.whisperServer = ""
			logTail, _ := os.ReadFile(logPath)
			if len(logTail) > 4000 {
				logTail = logTail[len(logTail)-4000:]
			}
			return fmt.Errorf("Whisper server exited before loading its model: %v; %s", processErr, strings.TrimSpace(string(logTail)))
		default:
		}

		response, requestErr := client.Get(p.whisperURL + "/health")
		if requestErr == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				p.service.log(fmt.Sprintf("Whisper model loaded and ready (%s, %d CPU threads, %s)", language, threads, filepath.Base(root)), "Info", false)
				return nil
			}
		}
		time.Sleep(250 * time.Millisecond)
	}

	p.stopWhisperServerLocked()
	logTail, _ := os.ReadFile(logPath)
	if len(logTail) > 4000 {
		logTail = logTail[len(logTail)-4000:]
	}
	return fmt.Errorf("timed out waiting for whisper-server to load the selected model; %s", strings.TrimSpace(string(logTail)))
}

func (p *windowsPlatform) stopWhisperServerLocked() {
	command := p.whisperCmd
	done := p.whisperDone
	p.whisperCmd = nil
	p.whisperDone = nil
	p.whisperURL = ""
	p.whisperModel = ""
	p.whisperServer = ""
	if command == nil || command.Process == nil {
		return
	}
	_ = command.Process.Kill()
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
}

func (p *windowsPlatform) transcribeWithWhisperServer(wavPath, language, prompt string) (string, error) {
	serverCheckStarted := time.Now()
	if err := p.ensureWhisperServer(language); err != nil {
		return "", err
	}
	if elapsed := time.Since(serverCheckStarted); elapsed >= 250*time.Millisecond {
		p.service.log(fmt.Sprintf("Whisper server startup/readiness check took %.2fs", elapsed.Seconds()), "Info", false)
	}

	p.asrMu.Lock()
	defer p.asrMu.Unlock()
	if p.whisperCmd == nil || p.whisperURL == "" {
		return "", fmt.Errorf("Whisper server is not running")
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	input, err := os.Open(wavPath)
	if err != nil {
		return "", err
	}
	part, err := writer.CreateFormFile("file", filepath.Base(wavPath))
	if err != nil {
		_ = input.Close()
		return "", err
	}
	_, copyErr := io.Copy(part, input)
	closeErr := input.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err := writer.WriteField("response_format", "json"); err != nil {
		return "", err
	}
	if err := writer.WriteField("language", strings.SplitN(strings.ToLower(language), "-", 2)[0]); err != nil {
		return "", err
	}
	if err := writer.WriteField("temperature", "0"); err != nil {
		return "", err
	}
	if err := writer.WriteField("temperature_inc", "0"); err != nil {
		return "", err
	}
	if err := writer.WriteField("best_of", "1"); err != nil {
		return "", err
	}
	if err := writer.WriteField("beam_size", "1"); err != nil {
		return "", err
	}
	if strings.TrimSpace(prompt) != "" {
		if err := writer.WriteField("prompt", prompt); err != nil {
			return "", err
		}
	}
	if err := writer.Close(); err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.whisperURL+"/inference", &body)
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response, err := (&http.Client{Timeout: 3 * time.Minute}).Do(request)
	if err != nil {
		return "", fmt.Errorf("send recording to Whisper server: %w", err)
	}
	defer response.Body.Close()

	data, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Whisper server returned %s: %s", response.Status, strings.TrimSpace(string(data)))
	}

	var result struct {
		Text  string `json:"text"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return "", fmt.Errorf("decode Whisper server response: %w: %s", err, strings.TrimSpace(string(data)))
	}
	if result.Error != "" {
		return "", fmt.Errorf("Whisper server inference failed: %s", result.Error)
	}
	return strings.TrimSpace(result.Text), nil
}

func (p *windowsPlatform) closeWhisperServer() {
	p.asrMu.Lock()
	p.stopWhisperServerLocked()
	p.asrMu.Unlock()
}
