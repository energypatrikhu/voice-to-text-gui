//go:build windows

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	sherpaRuntimeURL = "https://github.com/k2-fsa/sherpa-onnx/releases/download/v1.13.8/sherpa-onnx-v1.13.8-win-x64-shared-MT-Release.tar.bz2"
	sherpaRuntimeSHA = "6dffdc715a4465b989446a6105265d2cb345e7101591a17d35534b6758f6e8df"

	qwen3ASRModelName = "sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25"
	qwen3ASRArchiveURL = "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/" + qwen3ASRModelName + ".tar.bz2"
	qwen3ASRArchiveSHA = "393f8a14e2f5fb96746aaab342997a40641001fbd5bf9592a080a8329178ee96"
)

type speechAssetProgress func(message string)

var (
	speechProvisionMu sync.Mutex
	asrProvisionMu sync.Mutex
)

func ensureSherpaRuntime(dataDir string, progress speechAssetProgress) (string, error) {
	speechProvisionMu.Lock()
	defer speechProvisionMu.Unlock()

	root := filepath.Join(dataDir, "speech")
	cache := filepath.Join(root, "downloads")
	extractDir := filepath.Join(root, "sherpa-runtime-mt-unpacked")
	runtimeDir := filepath.Join(root, "sherpa-runtime-mt")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", fmt.Errorf("create speech asset directory: %w", err)
	}

	capiDLL := filepath.Join(runtimeDir, "sherpa-onnx-c-api.dll")
	runtimeVersion := "v1.13.8-win-x64-shared-MT-Release"
	versionFile := filepath.Join(runtimeDir, ".runtime-version")
	versionData, versionErr := os.ReadFile(versionFile)
	runtimeReady := versionErr == nil && strings.TrimSpace(string(versionData)) == runtimeVersion &&
		regularSpeechFile(capiDLL) &&
		regularSpeechFile(filepath.Join(runtimeDir, "sherpa-onnx-cxx-api.dll")) &&
		regularSpeechFile(filepath.Join(runtimeDir, "onnxruntime.dll"))
	if !runtimeReady {
		if progress != nil {
			progress("Downloading offline speech engine (Sherpa-ONNX shared-MT)")
		}
		archive := filepath.Join(cache, "sherpa-onnx-runtime.tar.bz2")
		if err := downloadSpeechAsset(sherpaRuntimeURL, archive, sherpaRuntimeSHA, progress); err != nil {
			return "", fmt.Errorf("download Sherpa-ONNX runtime: %w", err)
		}
		if err := os.RemoveAll(extractDir); err != nil {
			return "", fmt.Errorf("clean previous Sherpa-ONNX extraction: %w", err)
		}
		if err := extractTarBz2(archive, extractDir); err != nil {
			return "", fmt.Errorf("extract Sherpa-ONNX runtime: %w", err)
		}
		if err := os.RemoveAll(runtimeDir); err != nil {
			return "", fmt.Errorf("replace previous Sherpa-ONNX runtime: %w", err)
		}
		if err := copySherpaRuntime(extractDir, runtimeDir); err != nil {
			return "", fmt.Errorf("install Sherpa-ONNX runtime: %w", err)
		}
		if err := os.WriteFile(versionFile, []byte(runtimeVersion+"\n"), 0o600); err != nil {
			return "", fmt.Errorf("write Sherpa-ONNX runtime version: %w", err)
		}
		_ = os.Remove(archive)
	}
	return capiDLL, nil
}

func ensureSherpaAssets(dataDir, language string, progress speechAssetProgress) (string, string, string, string, error) {
	capiDLL, err := ensureSherpaRuntime(dataDir, progress)
	if err != nil {
		return "", "", "", "", err
	}

	root := filepath.Join(dataDir, "speech")
	cache := filepath.Join(root, "downloads")
	voice := "hu_HU-berta-medium"
	if strings.HasPrefix(strings.ToLower(language), "en") {
		voice = "en_US-libritts_r-medium"
	}
	voiceDir := filepath.Join(root, "voices", voice)
	model := filepath.Join(voiceDir, voice+".onnx")
	tokens := filepath.Join(voiceDir, "tokens.txt")
	data := filepath.Join(voiceDir, "espeak-ng-data")
	if !completePiperVoice(model, tokens, data) {
		if progress != nil {
			progress("Downloading " + voice + " offline speech voice")
		}
		archive := filepath.Join(cache, voice+".tar.bz2")
		url := "https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/vits-piper-" + voice + ".tar.bz2"
		if err := downloadSpeechAsset(url, archive, "", progress); err != nil {
			return "", "", "", "", fmt.Errorf("download %s voice: %w", voice, err)
		}
		if err := extractTarBz2(archive, voiceDir); err != nil {
			return "", "", "", "", fmt.Errorf("extract %s voice: %w", voice, err)
		}
		_ = os.Remove(archive)
		if !completePiperVoice(model, tokens, data) {
			return "", "", "", "", fmt.Errorf("the downloaded %s voice is incomplete", voice)
		}
	}
	return capiDLL, model, tokens, data, nil
}

func ensureQwen3ASRAssets(dataDir string, progress speechAssetProgress) (string, string, string, string, string, error) {
	asrProvisionMu.Lock()
	defer asrProvisionMu.Unlock()

	library, err := ensureSherpaRuntime(dataDir, progress)
	if err != nil {
		return "", "", "", "", "", err
	}
	root := filepath.Join(dataDir, "speech")
	cache := filepath.Join(root, "downloads")
	modelDir := filepath.Join(root, "models", qwen3ASRModelName)
	convFrontend := filepath.Join(modelDir, "conv_frontend.onnx")
	encoder := filepath.Join(modelDir, "encoder.int8.onnx")
	decoder := filepath.Join(modelDir, "decoder.int8.onnx")
	tokenizerDir := filepath.Join(modelDir, "tokenizer")

	modelReady := regularSpeechFile(convFrontend) &&
		regularSpeechFile(encoder) &&
		regularSpeechFile(decoder) &&
		regularSpeechFile(filepath.Join(tokenizerDir, "vocab.json")) &&
		regularSpeechFile(filepath.Join(tokenizerDir, "merges.txt")) &&
		regularSpeechFile(filepath.Join(tokenizerDir, "tokenizer_config.json"))
	if !modelReady {
		if progress != nil {
			progress("Downloading Qwen3-ASR 0.6B multilingual INT8 model (approximately 839 MiB)")
		}
		if err := os.MkdirAll(cache, 0o700); err != nil {
			return "", "", "", "", "", err
		}
		archive := filepath.Join(cache, qwen3ASRModelName+".tar.bz2")
		if err := downloadSpeechAsset(qwen3ASRArchiveURL, archive, qwen3ASRArchiveSHA, progress); err != nil {
			return "", "", "", "", "", fmt.Errorf("download Qwen3-ASR model: %w", err)
		}
		if err := os.RemoveAll(modelDir); err != nil {
			return "", "", "", "", "", err
		}
		if err := extractTarBz2(archive, modelDir); err != nil {
			return "", "", "", "", "", fmt.Errorf("extract Qwen3-ASR model: %w", err)
		}
		_ = os.Remove(archive)

		modelReady = regularSpeechFile(convFrontend) &&
			regularSpeechFile(encoder) &&
			regularSpeechFile(decoder) &&
			regularSpeechFile(filepath.Join(tokenizerDir, "vocab.json")) &&
			regularSpeechFile(filepath.Join(tokenizerDir, "merges.txt")) &&
			regularSpeechFile(filepath.Join(tokenizerDir, "tokenizer_config.json"))
		if !modelReady {
			return "", "", "", "", "", fmt.Errorf("downloaded Qwen3-ASR model is incomplete")
		}
	}

	// The previous Nemotron model is no longer used. Remove its cached files
	// after Qwen3 has been verified to reclaim disk space.
	_ = os.RemoveAll(filepath.Join(root, "models", "sherpa-onnx-nemotron-3.5-asr-streaming-0.6b-1120ms-int8-2026-06-11"))

	return library, convFrontend, encoder, decoder, tokenizerDir, nil
}

func (p *windowsPlatform) ensureASREngine() error {
	library, convFrontend, encoder, decoder, tokenizerDir, err := ensureQwen3ASRAssets(p.service.dataDir, func(message string) {
		p.service.log("Speech assets: "+message, "Info", false)
	})
	if err != nil {
		return err
	}
	if p.speechClosed.Load() {
		return fmt.Errorf("speech runtime is shutting down")
	}
	key := strings.Join([]string{library, convFrontend, encoder, decoder, tokenizerDir}, "|")
	p.asrMu.Lock()
	defer p.asrMu.Unlock()
	if p.speechClosed.Load() {
		return fmt.Errorf("speech runtime is shutting down")
	}
	if p.asrEngine != nil && p.asrModelKey == key {
		return nil
	}
	if p.asrEngine != nil {
		p.asrEngine.Close()
		p.asrEngine = nil
		p.asrModelKey = ""
	}
	engine, err := newSherpaASREngine(library, convFrontend, encoder, decoder, tokenizerDir)
	if err != nil {
		return err
	}
	p.asrEngine = engine
	p.asrModelKey = key
	return nil
}

func (p *windowsPlatform) releaseASREngine() {
	p.asrMu.Lock()
	engine := p.asrEngine
	p.asrEngine = nil
	p.asrModelKey = ""
	p.asrMu.Unlock()
	if engine != nil {
		engine.Close()
	}
}

func (p *windowsPlatform) transcribeWithSherpa(samples []float32) (string, error) {
	p.asrMu.Lock()
	engine := p.asrEngine
	p.asrMu.Unlock()
	if engine == nil {
		if err := p.ensureASREngine(); err != nil {
			return "", err
		}
		p.asrMu.Lock()
		engine = p.asrEngine
		p.asrMu.Unlock()
	}
	if engine == nil {
		return "", fmt.Errorf("Sherpa-ONNX recognizer is not initialized")
	}
	return engine.Transcribe(samples)
}

func (p *windowsPlatform) prepareSpeechAssets(announceStartup bool) {
	p.speechRefreshMu.Lock()
	defer p.speechRefreshMu.Unlock()
	if p.speechClosed.Load() {
		return
	}

	config := p.service.configSnapshot()
	ttsLanguage := stringValue(nestedMap(config, "feedback")["language"])
	if ttsLanguage == "" {
		ttsLanguage = "hu"
	}
	if err := p.ensureASREngine(); err != nil {
		p.service.log("Automatic speech recognition setup failed: "+err.Error(), "Error", false)
	} else {
		p.service.log("Speech recognition is ready (engine=Sherpa-ONNX Qwen3-ASR 0.6B INT8, language=auto; Hungarian supported, backend=CPU)", "Info", false)
	}

	feedback := nestedMap(config, "feedback")
	speechEnabled := boolValue(nestedMap(feedback, "speech")["enabled"])
	var ttsErr error
	if p.speechClosed.Load() {
		return
	}
	if speechEnabled {
		ttsErr = p.ensureTTSEngine(ttsLanguage)
	} else {
		p.releaseTTSEngine()
	}
	if ttsErr != nil {
		p.service.log("Automatic speech synthesis setup failed: "+ttsErr.Error(), "Error", false)
	} else if speechEnabled {
		p.service.log("Speech synthesis is ready and its selected voice is loaded ("+ttsLanguage+")", "Info", false)
	}

	if announceStartup && speechEnabled && ttsErr == nil && !p.speechClosed.Load() {
		p.service.speakFeedback(p.service.translation("Application started!", "speechFeedback", "index", "appStarted"))
	}
}

func completePiperVoice(model, tokens, dataDir string) bool {
	for _, path := range []string{
		model, tokens,
		filepath.Join(dataDir, "phontab"),
		filepath.Join(dataDir, "phonindex"),
		filepath.Join(dataDir, "phondata"),
		filepath.Join(dataDir, "intonations"),
	} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
	}
	return true
}

func verifiedFile(path, expectedSHA string) bool {
	if expectedSHA == "" {
		info, err := os.Stat(path)
		return err == nil && info.Mode().IsRegular() && info.Size() > 0
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return false
	}
	return hex.EncodeToString(hash.Sum(nil)) == strings.ToLower(expectedSHA)
}

func downloadSpeechAsset(url, destination, expectedSHA string, progress speechAssetProgress) error {
	if verifiedFile(destination, expectedSHA) {
		return nil
	}
	_ = os.Remove(destination)
	temp := destination + ".download"
	_ = os.Remove(temp)

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "Voice-To-Text-Wails/1.0")
	response, err := (&http.Client{Timeout: 0}).Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download server returned HTTP %s", response.Status)
	}

	file, err := os.OpenFile(temp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	reader := &speechProgressReader{reader: response.Body, total: response.ContentLength, progress: progress}
	_, copyErr := io.CopyBuffer(io.MultiWriter(file, hash), reader, make([]byte, 256*1024))
	closeErr := file.Close()
	if copyErr != nil {
		_ = os.Remove(temp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(temp)
		return closeErr
	}
	if expectedSHA != "" && hex.EncodeToString(hash.Sum(nil)) != strings.ToLower(expectedSHA) {
		_ = os.Remove(temp)
		return fmt.Errorf("SHA-256 verification failed for %s", filepath.Base(destination))
	}
	if err := os.Rename(temp, destination); err != nil {
		_ = os.Remove(temp)
		return err
	}
	if progress != nil {
		progress("Downloaded " + filepath.Base(destination))
	}
	return nil
}

type speechProgressReader struct {
	reader io.Reader
	total int64
	read int64
	lastStep int64
	progress speechAssetProgress
}

func (r *speechProgressReader) Read(buffer []byte) (int, error) {
	n, err := r.reader.Read(buffer)
	r.read += int64(n)
	if r.progress != nil && r.total > 0 {
		step := r.read * 10 / r.total
		if step > r.lastStep && step <= 10 {
			r.lastStep = step
			r.progress(fmt.Sprintf("Download progress: %d%%", step*10))
		}
	}
	return n, err
}

func extractTarBz2(archive, destination string) error {
	if err := os.MkdirAll(destination, 0o700); err != nil {
		return err
	}
	command := exec.Command("tar.exe", "-xjf", archive, "-C", destination, "--strip-components=1")
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("tar extraction failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func regularSpeechFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func copySherpaRuntime(runtimeDir, destination string) error {
	if err := os.MkdirAll(destination, 0o700); err != nil {
		return err
	}
	var dlls []string
	foundSherpaAPI, foundSherpaCXX, foundONNX := false, false, false
	err := filepath.WalkDir(runtimeDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(path), ".dll") {
			return nil
		}
		dlls = append(dlls, path)
		if strings.EqualFold(entry.Name(), "sherpa-onnx-c-api.dll") {
			foundSherpaAPI = true
		}
		if strings.EqualFold(entry.Name(), "sherpa-onnx-cxx-api.dll") {
			foundSherpaCXX = true
		}
		if strings.EqualFold(entry.Name(), "onnxruntime.dll") {
			foundONNX = true
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !foundSherpaAPI || !foundSherpaCXX || !foundONNX {
		return fmt.Errorf("Sherpa-ONNX shared runtime DLLs were not found in the runtime archive (c-api=%t cxx-api=%t onnxruntime=%t)", foundSherpaAPI, foundSherpaCXX, foundONNX)
	}
	for _, source := range dlls {
		if err := copyFile(source, filepath.Join(destination, filepath.Base(source))); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
