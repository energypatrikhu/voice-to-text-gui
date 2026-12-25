//go:build windows

package main

import (
	"context"
	"crypto/sha256"
	"errors"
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
	// Piper TTS remains on v1.13.8 because Sherpa-ONNX 2.x deprecated
	// the VITS espeak-ng data_dir path used by the bundled Piper voices.
	sherpaRuntimeURL = "https://github.com/k2-fsa/sherpa-onnx/releases/download/v1.13.8/sherpa-onnx-v1.13.8-win-x64-shared-MT-Release.tar.bz2"
	sherpaRuntimeSHA = "6dffdc715a4465b989446a6105265d2cb345e7101591a17d35534b6758f6e8df"

	// These model assets are pinned to the audited tts-models release tag.
	// SHA-256 digests are taken from the GitHub release asset metadata.
	sherpaModelsRelease = "tts-models"
	sherpaModelsCommit  = "38ad05bdf8163e31275288d4e9945508d34cbf25"
)

var piperVoiceArchiveSHA256 = map[string]string{
	"hu_HU-berta-medium":    "a00ba073fa7f8e1b2be58f881b24892e2dca16c3c5979ee4ea4bc6ccdd89dbc0",
	"en_US-libritts_r-medium": "10dc268f3e371696d721486123e2705a9fc1faa113491979fde4d88dba1f1b1c",
}

type speechAssetProgress func(message string)

var (
	speechProvisionMu sync.Mutex
	asrProvisionMu sync.Mutex
)

func ensureSherpaRuntime(dataDir string, progress speechAssetProgress) (string, error) {
	return ensureSherpaRuntimeAt(
		dataDir,
		"sherpa-runtime-mt",
		"sherpa-runtime-mt-unpacked",
		"sherpa-onnx-runtime-v1.13.8.tar.bz2",
		"v1.13.8-win-x64-shared-MT-Release",
		sherpaRuntimeURL,
		sherpaRuntimeSHA,
		progress,
	)
}


func ensureSherpaRuntimeAt(
	dataDir, runtimeDirName, extractDirName, archiveName, runtimeVersion, url, expectedSHA string,
	progress speechAssetProgress,
) (string, error) {
	speechProvisionMu.Lock()
	defer speechProvisionMu.Unlock()

	root := filepath.Join(dataDir, "speech")
	cache := filepath.Join(root, "downloads")
	extractDir := filepath.Join(root, extractDirName)
	runtimeDir := filepath.Join(root, runtimeDirName)
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", fmt.Errorf("create speech asset directory: %w", err)
	}

	capiDLL := filepath.Join(runtimeDir, "sherpa-onnx-c-api.dll")
	versionFile := filepath.Join(runtimeDir, ".runtime-version")
	versionData, versionErr := os.ReadFile(versionFile)
	runtimeReady := versionErr == nil && strings.TrimSpace(string(versionData)) == runtimeVersion &&
		regularSpeechFile(capiDLL) &&
		regularSpeechFile(filepath.Join(runtimeDir, "sherpa-onnx-cxx-api.dll")) &&
		regularSpeechFile(filepath.Join(runtimeDir, "onnxruntime.dll"))
	if !runtimeReady {
		if progress != nil {
			progress("Downloading Sherpa-ONNX " + runtimeVersion)
		}
		archive := filepath.Join(cache, archiveName)
		if err := downloadSpeechAsset(url, archive, expectedSHA, progress); err != nil {
			return "", fmt.Errorf("download Sherpa-ONNX runtime %s: %w", runtimeVersion, err)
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
		_ = os.RemoveAll(extractDir)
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
	expectedVoiceSHA, ok := piperVoiceArchiveSHA256[voice]
	if !ok {
		return "", "", "", "", fmt.Errorf("no pinned SHA-256 is configured for Piper voice %s", voice)
	}
	voicePinPath := filepath.Join(voiceDir, ".asset-sha256")
	voicePinData, voicePinErr := os.ReadFile(voicePinPath)
	voiceReady := voicePinErr == nil &&
		strings.EqualFold(strings.TrimSpace(string(voicePinData)), expectedVoiceSHA) &&
		completePiperVoice(model, tokens, data)
	if !voiceReady {
		if progress != nil {
			progress("Downloading pinned " + voice + " offline speech voice")
		}
		archive := filepath.Join(cache, voice+".tar.bz2")
		url := "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + sherpaModelsRelease + "/vits-piper-" + voice + ".tar.bz2"
		if err := downloadSpeechAsset(url, archive, expectedVoiceSHA, progress); err != nil {
			return "", "", "", "", fmt.Errorf("download pinned %s voice: %w", voice, err)
		}
		if err := os.RemoveAll(voiceDir); err != nil {
			return "", "", "", "", fmt.Errorf("replace previous %s voice: %w", voice, err)
		}
		if err := extractTarBz2(archive, voiceDir); err != nil {
			return "", "", "", "", fmt.Errorf("extract %s voice: %w", voice, err)
		}
		_ = os.Remove(archive)
		if !completePiperVoice(model, tokens, data) {
			return "", "", "", "", fmt.Errorf("the downloaded %s voice is incomplete", voice)
		}
		if err := os.WriteFile(voicePinPath, []byte(expectedVoiceSHA+"\n"), 0o600); err != nil {
			return "", "", "", "", fmt.Errorf("record pinned %s voice checksum: %w", voice, err)
		}
	}
	return capiDLL, model, tokens, data, nil
}


func (p *windowsPlatform) ensureASREngine() error {
	runtimeDir, modelPath, err := ensureWhisperASRAssets(p.service.dataDir, func(message string) {
		p.service.log("Speech assets: "+message, "Info", false)
	})
	if err != nil {
		return err
	}
	if p.speechClosed.Load() {
		return fmt.Errorf("speech runtime is shutting down")
	}
	key := strings.Join([]string{runtimeDir, modelPath}, "|")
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
	engine, err := newWhisperASREngine(
		filepath.Join(runtimeDir, "whisper-server.exe"),
		modelPath,
	)
	if err != nil {
		return fmt.Errorf("initialize Hungarian Whisper Turbo: %w", err)
	}

	p.service.log("Warming up Whisper server (provider="+strings.ToUpper(engine.provider)+")", "Info", false)
	warmupStarted := time.Now()
	if err := engine.WarmUp(); err != nil {
		p.service.log("Whisper pre-warm-up failed; recognition remains available but its first request may be slower: "+err.Error(), "Warning", false)
	} else {
		p.service.log(fmt.Sprintf("Whisper inference pre-warm-up completed in %.2fs", time.Since(warmupStarted).Seconds()), "Info", false)
	}

	p.asrEngine = engine
	p.asrModelKey = key
	return nil
}

func (p *windowsPlatform) transcribeWithWhisper(samples []float32, language string) (string, error) {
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
		return "", fmt.Errorf("Whisper.cpp recognizer is not initialized")
	}
	config := p.service.configSnapshot()
	phrases := make([]string, 0)
	if configured, ok := nestedMap(config, "speechRecognition")["customWordsAndPhrases"].([]any); ok {
		for _, value := range configured {
			if phrase, ok := value.(string); ok {
				phrases = append(phrases, phrase)
			}
		}
	}
	return engine.Transcribe(samples, language, phrases)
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

func (p *windowsPlatform) prepareSpeechAssets(announceStartup bool) error {
	defer p.service.emitSpeechEngineStatus()
	p.speechRefreshMu.Lock()
	defer p.speechRefreshMu.Unlock()
	if p.speechClosed.Load() {
		return fmt.Errorf("speech runtime is shutting down")
	}

	config := p.service.configSnapshot()
	ttsLanguage := stringValue(nestedMap(config, "feedback")["language"])
	if ttsLanguage == "" {
		ttsLanguage = "hu"
	}

	var setupErrors []error
	asrErr := p.ensureASREngine()
	if asrErr != nil {
		p.service.log("Automatic speech recognition setup failed: "+asrErr.Error(), "Error", false)
		setupErrors = append(setupErrors, fmt.Errorf("speech recognition: %w", asrErr))
	} else {
		p.asrMu.Lock()
		provider := "unknown"
		if p.asrEngine != nil {
			provider = p.asrEngine.provider
		}
		p.asrMu.Unlock()
		runtimeVersion := strings.TrimPrefix(whisperRuntimeVersion, "li-ruijie/whisper-cpp-win-vulkan@")
		p.service.log(fmt.Sprintf("Speech recognition is ready (engine=whisper.cpp %s, model=Hungarian Whisper Large-v3 Turbo Q5_0, loaded via %s)", runtimeVersion, strings.ToUpper(provider)), "Info", false)
	}

	feedback := nestedMap(config, "feedback")
	speechEnabled := boolValue(nestedMap(feedback, "speech")["enabled"])
	var ttsErr error
	if p.speechClosed.Load() {
		return fmt.Errorf("speech runtime is shutting down")
	}
	if speechEnabled {
		ttsErr = p.ensureTTSEngine(ttsLanguage)
	} else {
		p.releaseTTSEngine()
	}
	if ttsErr != nil {
		p.service.log("Automatic speech synthesis setup failed: "+ttsErr.Error(), "Error", false)
		setupErrors = append(setupErrors, fmt.Errorf("speech synthesis: %w", ttsErr))
	} else if speechEnabled {
		p.service.log("Speech synthesis is ready and its selected voice is loaded ("+ttsLanguage+")", "Info", false)
	}

	if err := errors.Join(setupErrors...); err != nil {
		return err
	}
	if announceStartup && speechEnabled && !p.speechClosed.Load() {
		p.service.speakFeedback(p.service.translation("Application started!", "speechFeedback", "index", "appStarted"))
	}
	return nil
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

func sha256Matches(digest []byte, expected string) bool {
	return expected != "" && strings.HasPrefix(hex.EncodeToString(digest), strings.ToLower(expected))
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
	return sha256Matches(hash.Sum(nil), expectedSHA)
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
	if expectedSHA != "" && !sha256Matches(hash.Sum(nil), expectedSHA) {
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
