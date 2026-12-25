//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

const whisperASRSampleRate = 16000

// whisperASRLanguageCode keeps the recognition request aligned with the
// bundled Hungarian-finetuned model. The Whisper server and model are
// intentionally configured for Hungarian, regardless of UI locale spelling.
func whisperASRLanguageCode(_ string) string {
	return "hu"
}

const whisperServerOutputMaxBytes = 64 << 10

// whisperServerBackend reports the backend that actually received model weights.
// whisper.cpp v1.9.6 logs one "total size" line per backend in whisper_model_load.
// A positive Vulkan buffer is proof that the model was allocated on the Vulkan
// device; merely finding a Vulkan device or attempting backend initialization is
// not sufficient because initialization can fail and leave the CPU as the only
// active backend.
func whisperServerBackend(serverOutput string) string {
	for _, line := range strings.Split(serverOutput, "\n") {
		fields := strings.Fields(line)
		for i, field := range fields {
			if !strings.EqualFold(strings.TrimSuffix(field, ":"), "whisper_model_load") {
				continue
			}
			if i+5 >= len(fields) ||
				!strings.HasPrefix(strings.ToLower(fields[i+1]), "vulkan") ||
				!strings.EqualFold(fields[i+2], "total") ||
				!strings.EqualFold(fields[i+3], "size") ||
				fields[i+4] != "=" {
				continue
			}

			sizeMB, err := strconv.ParseFloat(fields[i+5], 64)
			if err == nil && sizeMB > 0 {
				return "Vulkan"
			}
		}
	}
	return "CPU"
}


// whisperServerOutput keeps only the most recent startup diagnostics and is
// safe for the stdout/stderr copy goroutines used by os/exec.
type whisperServerOutput struct {
	mu   sync.Mutex
	data []byte
}

func (o *whisperServerOutput) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return 0, nil
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	if n >= whisperServerOutputMaxBytes {
		o.data = append(o.data[:0], p[n-whisperServerOutputMaxBytes:]...)
		return n, nil
	}

	if overflow := len(o.data) + n - whisperServerOutputMaxBytes; overflow > 0 {
		copy(o.data, o.data[overflow:])
		o.data = o.data[:len(o.data)-overflow]
	}
	o.data = append(o.data, p...)
	return n, nil
}

func (o *whisperServerOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return string(o.data)
}

type whisperASREngine struct {
	cmd        *exec.Cmd
	cancel     context.CancelFunc
	ctx        context.Context
	done       chan struct{}
	processMu  sync.Mutex
	processErr error
	baseURL    string
	client     *http.Client
	provider   string
	output     *whisperServerOutput
	mu         sync.Mutex
}

func newWhisperASREngine(serverPath, modelPath string) (*whisperASREngine, error) {
	serverPath, err := filepath.Abs(serverPath)
	if err != nil {
		return nil, fmt.Errorf("resolve whisper-server path: %w", err)
	}
	modelPath, err = filepath.Abs(modelPath)
	if err != nil {
		return nil, fmt.Errorf("resolve Whisper model path: %w", err)
	}

	threads := max(1, min(8, runtime.NumCPU()))
	engine, gpuErr := startWhisperServer(serverPath, modelPath, threads, false)
	if gpuErr == nil {
		engine.provider = whisperServerBackend(engine.output.String())
		return engine, nil
	}

	engine, cpuErr := startWhisperServer(serverPath, modelPath, threads, true)
	if cpuErr != nil {
		return nil, fmt.Errorf("start Vulkan-enabled Whisper server: %v; CPU fallback: %w", gpuErr, cpuErr)
	}
	engine.provider = "CPU"
	return engine, nil
}

func whisperServerArguments(modelPath string, threads, port int, forceCPU bool) []string {
	args := []string{
		"-m", modelPath,
		"-t", strconv.Itoa(threads),
		"-l", "hu",
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(port),
		"-nt",
		"-bo", "1",
	}
	// The v1.9.6 server already defaults no_context=true. Its parser does not
	// accept -nc (despite the README documenting it), and exits on unknown args.
	if forceCPU {
		args = append(args, "-ng")
	}
	return args
}

func startWhisperServer(serverPath, modelPath string, threads int, forceCPU bool) (*whisperASREngine, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("reserve local Whisper server port: %w", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	args := whisperServerArguments(modelPath, threads, port, forceCPU)

	cmd := exec.CommandContext(ctx, serverPath, args...)
	cmd.Dir = filepath.Dir(serverPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	output := &whisperServerOutput{}
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("start whisper-server.exe: %w", err)
	}

	engine := &whisperASREngine{
		cmd:      cmd,
		cancel:   cancel,
		ctx:      ctx,
		done:     make(chan struct{}),
		baseURL:  "http://127.0.0.1:" + strconv.Itoa(port),
		client:   &http.Client{Timeout: 10 * time.Minute},
		provider: "automatic",
		output:   output,
	}
	go func() {
		err := cmd.Wait()
		engine.processMu.Lock()
		engine.processErr = err
		engine.processMu.Unlock()
		close(engine.done)
	}()

	if err := engine.waitUntilReady(3 * time.Minute); err != nil {
		engine.stopProcess()
		return nil, err
	}
	return engine, nil
}

func (e *whisperASREngine) waitUntilReady(timeout time.Duration) error {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	probe := &http.Client{Timeout: time.Second}

	for {
		if err := e.processError(); err != nil {
			return e.startupFailure("whisper-server.exe exited before becoming ready", err)
		}

		response, err := probe.Get(e.baseURL + "/")
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return nil
			}
		}

		select {
		case <-deadline.C:
			return e.startupFailure(fmt.Sprintf("whisper-server.exe did not become ready within %s", timeout), nil)
		case <-e.done:
			return e.startupFailure("whisper-server.exe exited before becoming ready", e.currentProcessError())
		case <-ticker.C:
		}
	}
}

func (e *whisperASREngine) currentProcessError() error {
	e.processMu.Lock()
	defer e.processMu.Unlock()
	if e.processErr != nil {
		return e.processErr
	}
	return fmt.Errorf("process exited successfully with exit code 0")
}

func (e *whisperASREngine) startupFailure(reason string, cause error) error {
	details := []string{reason}
	if cause != nil {
		details = append(details, cause.Error())
	}
	if e.output != nil {
		if output := strings.TrimSpace(e.output.String()); output != "" {
			details = append(details, "server output: "+output)
		}
	}
	return fmt.Errorf("%s", strings.Join(details, "; "))
}

func (e *whisperASREngine) processError() error {
	select {
	case <-e.done:
		return e.currentProcessError()
	default:
		return nil
	}
}

func (e *whisperASREngine) stopProcess() {
	if e.cancel != nil {
		e.cancel()
	}
	if e.done == nil {
		return
	}

	select {
	case <-e.done:
		return
	case <-time.After(5 * time.Second):
	}
	if e.cmd != nil && e.cmd.Process != nil {
		_ = e.cmd.Process.Kill()
	}
	select {
	case <-e.done:
	case <-time.After(2 * time.Second):
	}
}

func (e *whisperASREngine) WarmUp() error {
	samples := make([]float32, whisperASRSampleRate*2)
	for i := range samples {
		timeSeconds := float64(i) / float64(whisperASRSampleRate)
		samples[i] = float32(
			0.035*math.Sin(2*math.Pi*137*timeSeconds) +
				0.018*math.Sin(2*math.Pi*271*timeSeconds),
		)
	}
	_, err := e.Transcribe(samples, "hu", nil)
	return err
}

func whisperInitialPrompt(phrases []string) string {
	seen := make(map[string]struct{}, len(phrases))
	cleaned := make([]string, 0, len(phrases))
	for _, phrase := range phrases {
		phrase = strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, phrase))
		if phrase == "" {
			continue
		}
		key := strings.ToLower(phrase)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, phrase)
	}
	if len(cleaned) == 0 {
		return ""
	}

	prompt := "A következő szavak és kifejezések írásmódja: " + strings.Join(cleaned, "; ") + "."
	// Keep the initial prompt comfortably within Whisper's text-context budget.
	runes := []rune(prompt)
	if len(runes) > 800 {
		prompt = string(runes[:800])
	}
	return prompt
}

func (e *whisperASREngine) Transcribe(samples []float32, language string, customWordsAndPhrases []string) (string, error) {
	if len(samples) == 0 {
		return "", fmt.Errorf("no audio samples were provided")
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ctx == nil || e.ctx.Err() != nil {
		return "", fmt.Errorf("Whisper server is closed")
	}
	if err := e.processError(); err != nil {
		return "", fmt.Errorf("Whisper server is not running: %w", err)
	}

	wav, err := encodeWhisperWAV(samples)
	if err != nil {
		return "", err
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	audioPart, err := form.CreateFormFile("file", "recording.wav")
	if err != nil {
		return "", fmt.Errorf("create Whisper audio upload: %w", err)
	}
	if _, err := audioPart.Write(wav); err != nil {
		return "", fmt.Errorf("write Whisper audio upload: %w", err)
	}
	if strings.TrimSpace(language) == "" {
		language = "hu"
	}
	fields := [][2]string{
		{"language", language},
		{"response_format", "text"},
		{"temperature", "0.0"},
		{"temperature_inc", "0.0"},
		{"no_speech_thold", "0.6"},
		{"no_timestamps", "true"},
	}
	if prompt := whisperInitialPrompt(customWordsAndPhrases); prompt != "" {
		fields = append(fields,
			[2]string{"prompt", prompt},
			[2]string{"carry_initial_prompt", "true"},
		)
	}
	for _, field := range fields {
		if err := form.WriteField(field[0], field[1]); err != nil {
			return "", fmt.Errorf("write Whisper request parameter %s: %w", field[0], err)
		}
	}
	if err := form.Close(); err != nil {
		return "", fmt.Errorf("finish Whisper audio upload: %w", err)
	}

	requestContext, cancel := context.WithTimeout(e.ctx, 10*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(requestContext, http.MethodPost, e.baseURL+"/inference", &body)
	if err != nil {
		return "", fmt.Errorf("create Whisper inference request: %w", err)
	}
	request.Header.Set("Content-Type", form.FormDataContentType())

	response, err := e.client.Do(request)
	if err != nil {
		return "", fmt.Errorf("send audio to local Whisper server: %w", err)
	}
	defer response.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("read local Whisper response: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("local Whisper server returned HTTP %s: %s", response.Status, strings.TrimSpace(string(responseBody)))
	}
	return strings.TrimSpace(string(responseBody)), nil
}

func (e *whisperASREngine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopProcess()
	if e.client != nil {
		e.client.CloseIdleConnections()
	}
	e.cmd = nil
	e.ctx = nil
	e.cancel = nil
}

func encodeWhisperWAV(samples []float32) ([]byte, error) {
	if len(samples) > (int(^uint32(0))-36)/2 {
		return nil, fmt.Errorf("audio is too large for a WAV container")
	}
	dataSize := uint32(len(samples) * 2)
	wav := make([]byte, 44+int(dataSize))
	copy(wav[0:4], "RIFF")
	binary.LittleEndian.PutUint32(wav[4:8], 36+dataSize)
	copy(wav[8:12], "WAVE")
	copy(wav[12:16], "fmt ")
	binary.LittleEndian.PutUint32(wav[16:20], 16)
	binary.LittleEndian.PutUint16(wav[20:22], 1)
	binary.LittleEndian.PutUint16(wav[22:24], 1)
	binary.LittleEndian.PutUint32(wav[24:28], whisperASRSampleRate)
	binary.LittleEndian.PutUint32(wav[28:32], whisperASRSampleRate*2)
	binary.LittleEndian.PutUint16(wav[32:34], 2)
	binary.LittleEndian.PutUint16(wav[34:36], 16)
	copy(wav[36:40], "data")
	binary.LittleEndian.PutUint32(wav[40:44], dataSize)

	for i, sample := range samples {
		value := float64(sample)
		if math.IsNaN(value) || math.IsInf(value, 0) {
			value = 0
		}
		if value > 1 {
			value = 1
		} else if value < -1 {
			value = -1
		}

		var pcm int16
		if value < 0 {
			pcm = int16(math.Round(value * 32768))
		} else {
			pcm = int16(math.Round(value * 32767))
		}
		binary.LittleEndian.PutUint16(wav[44+i*2:], uint16(pcm))
	}
	return wav, nil
}
