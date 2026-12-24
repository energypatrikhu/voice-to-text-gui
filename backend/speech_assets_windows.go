//go:build windows

package main

import (
	"archive/zip"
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
	"strconv"
	"sync"
	"syscall"
	"time"
)

const (
	whisperBLASRuntimeURL = "https://github.com/ggml-org/whisper.cpp/releases/download/b5907/whisper-blas-bin-x64.zip"
	whisperBLASRuntimeSHA = "98a4691eb23a3a2afe91b0773bea5b2b4bcd5e7432a49e588724e84268711f11"
	whisperCUDA118RuntimeURL = "https://github.com/ggml-org/whisper.cpp/releases/download/b5907/whisper-bin-win-cuda-11.8.0-x64.zip"
	whisperCUDA118RuntimeSHA = "0ac127220f4f2f97b93a183327a67d177cdbd8c755f0d5c91b56fda7196eff77"
	whisperCUDA124RuntimeURL = "https://github.com/ggml-org/whisper.cpp/releases/download/b5907/whisper-bin-win-cuda-12.4.0-x64.zip"
	whisperCUDA124RuntimeSHA = "34f872ce724ca1ff0a4afca481853e5ee74250f8cb22153e499f953562846039"

	whisperHungarianURL = "https://huggingface.co/vatsonai/pusmogo-hu-001/resolve/main/ggml-pusmogo-hu-q5_0.bin"
	whisperHungarianSHA = "29a3c2a308a663f8d432d62225f41dfd6e10f79ed7856728eea18f7cdaf0b953"
	whisperEnglishURL   = "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-large-v3-turbo-q5_0.bin"
	whisperEnglishSHA   = "394221709cd5ad1f40c46e6031ca61bce88931e6e088c188294c6d5a55ffa7e2"

	whisperFastCPUModelURL = "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base-q5_1.bin"
	whisperFastCPUModelSHA = "422f1ae452ade6f30a004d7e5c6a43195e4433bc370bf23fac9cc591f01a8898"

	sherpaRuntimeURL = "https://github.com/k2-fsa/sherpa-onnx/releases/download/v1.13.8/sherpa-onnx-v1.13.8-win-x64-shared-MT-Release.tar.bz2"
	sherpaRuntimeSHA = "6dffdc715a4465b989446a6105265d2cb345e7101591a17d35534b6758f6e8df"
)

var (
	speechProvisionMu sync.Mutex
	whisperRuntimeDetectOnce sync.Once
	whisperRuntimeMu sync.RWMutex
	whisperRuntimeDetected whisperRuntimeSpec
)

type speechAssetProgress func(string)

type whisperRuntimeSpec struct {
	name        string
	url         string
	sha256      string
	version     string
	accelerated bool
}

var (
	whisperBLASRuntime = whisperRuntimeSpec{
		name: "whisper-blas",
		url: whisperBLASRuntimeURL,
		sha256: whisperBLASRuntimeSHA,
		version: "whisper.cpp-b5907-openblas-x64",
	}
	whisperCUDA118Runtime = whisperRuntimeSpec{
		name: "whisper-cuda-11.8",
		url: whisperCUDA118RuntimeURL,
		sha256: whisperCUDA118RuntimeSHA,
		version: "whisper.cpp-b5907-cuda-11.8-x64",
		accelerated: true,
	}
	whisperCUDA124Runtime = whisperRuntimeSpec{
		name: "whisper-cuda-12.4",
		url: whisperCUDA124RuntimeURL,
		sha256: whisperCUDA124RuntimeSHA,
		version: "whisper.cpp-b5907-cuda-12.4-x64",
		accelerated: true,
	}
)

func preferredWhisperRuntime() whisperRuntimeSpec {
	whisperRuntimeDetectOnce.Do(func() {
		backend := strings.ToLower(strings.TrimSpace(os.Getenv("VOICE_TO_TEXT_WHISPER_BACKEND")))
		selected := whisperBLASRuntime
		if backend == "cuda" || backend == "" || backend == "auto" {
			if detected, ok := detectNVIDIAWhisperRuntime(); ok {
				selected = detected
			}
		}
		whisperRuntimeMu.Lock()
		whisperRuntimeDetected = selected
		whisperRuntimeMu.Unlock()
	})
	whisperRuntimeMu.RLock()
	defer whisperRuntimeMu.RUnlock()
	return whisperRuntimeDetected
}

func preferWhisperCPUForSession() {
	whisperRuntimeMu.Lock()
	whisperRuntimeDetected = whisperBLASRuntime
	whisperRuntimeMu.Unlock()
}

func detectNVIDIAWhisperRuntime() (whisperRuntimeSpec, bool) {
	nvidiaSMI := ""
	if path, err := exec.LookPath("nvidia-smi.exe"); err == nil {
		nvidiaSMI = path
	} else if path, err := exec.LookPath("nvidia-smi"); err == nil {
		nvidiaSMI = path
	} else {
		for _, path := range []string{
			`C:\Windows\System32\nvidia-smi.exe`,
				`C:\Program Files\NVIDIA Corporation\NVSMI\nvidia-smi.exe`,
		} {
			if regularSpeechFile(path) {
				nvidiaSMI = path
				break
			}
		}
	}
	if nvidiaSMI == "" {
		return whisperRuntimeSpec{}, false
	}

	query := exec.Command(nvidiaSMI, "--query-gpu=name,memory.total", "--format=csv,noheader,nounits")
	query.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	gpuOutput, err := query.CombinedOutput()
	if err != nil || len(strings.TrimSpace(string(gpuOutput))) == 0 {
		return whisperRuntimeSpec{}, false
	}
	gpuAvailable := false
	for _, line := range strings.Split(strings.TrimSpace(string(gpuOutput)), "\n") {
		fields := strings.Split(line, ",")
		if len(fields) == 0 || strings.TrimSpace(fields[0]) == "" {
			continue
		}
		if len(fields) > 1 {
			if memoryMiB, parseErr := strconv.Atoi(strings.TrimSpace(fields[1])); parseErr == nil && memoryMiB < 2048 {
				continue
			}
		}
		gpuAvailable = true
		break
	}
	if !gpuAvailable {
		return whisperRuntimeSpec{}, false
	}

	versionCommand := exec.Command(nvidiaSMI)
	versionCommand.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	versionOutput, _ := versionCommand.CombinedOutput()
	for _, line := range strings.Split(string(versionOutput), "\n") {
		marker := "CUDA Version:"
		index := strings.Index(line, marker)
		if index < 0 {
			continue
		}
		version := strings.TrimSpace(strings.Trim(strings.TrimSpace(line[index+len(marker):]), "|"))
		parts := strings.SplitN(version, ".", 2)
		if len(parts) != 2 {
			break
		}
		major, majorErr := strconv.Atoi(parts[0])
		minorText := strings.FieldsFunc(parts[1], func(r rune) bool { return r < '0' || r > '9' })
		if majorErr != nil || len(minorText) == 0 {
			break
		}
		minor, minorErr := strconv.Atoi(minorText[0])
		if minorErr != nil {
			break
		}
		if major > 12 || (major == 12 && minor >= 4) {
			return whisperCUDA124Runtime, true
		}
		if major > 11 || (major == 11 && minor >= 8) {
			return whisperCUDA118Runtime, true
		}
		break
	}
	return whisperRuntimeSpec{}, false
}

func ensureWhisperAssets(dataDir, language string, progress speechAssetProgress) (string, string, error) {
	return ensureWhisperAssetsWithRuntime(dataDir, language, progress, preferredWhisperRuntime())
}

func ensureWhisperAssetsWithRuntime(dataDir, language string, progress speechAssetProgress, runtimeSpec whisperRuntimeSpec) (string, string, error) {
	speechProvisionMu.Lock()
	defer speechProvisionMu.Unlock()

	root := filepath.Join(dataDir, "speech")
	cache := filepath.Join(root, "downloads")
	modelDir := filepath.Join(root, "models")
	runtimeDir := filepath.Join(root, runtimeSpec.name)
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", "", fmt.Errorf("create speech asset directory: %w", err)
	}
	if err := os.MkdirAll(modelDir, 0o700); err != nil {
		return "", "", fmt.Errorf("create speech model directory: %w", err)
	}

	server := filepath.Join(runtimeDir, "whisper-server.exe")
	cli := filepath.Join(runtimeDir, "whisper-cli.exe")
	versionFile := filepath.Join(runtimeDir, ".runtime-version")
	versionData, versionErr := os.ReadFile(versionFile)
	runtimeReady := versionErr == nil && strings.TrimSpace(string(versionData)) == runtimeSpec.version &&
		regularSpeechFile(server) && regularSpeechFile(cli)
	if !runtimeReady {
		if progress != nil {
			if runtimeSpec.accelerated {
				progress(fmt.Sprintf("Downloading NVIDIA CUDA speech runtime (%s, about 700 MB, one time)", runtimeSpec.name))
			} else {
				progress("Downloading OpenBLAS CPU-optimized speech runtime")
			}
		}
		archiveName := filepath.Base(runtimeSpec.url)
		archive := filepath.Join(cache, archiveName)
		if err := downloadSpeechAsset(runtimeSpec.url, archive, runtimeSpec.sha256, progress); err != nil {
			return "", "", fmt.Errorf("download %s: %w", runtimeSpec.name, err)
		}
		if err := os.RemoveAll(runtimeDir); err != nil {
			return "", "", fmt.Errorf("replace previous %s runtime: %w", runtimeSpec.name, err)
		}
		if err := installWhisperZip(archive, runtimeDir); err != nil {
			return "", "", fmt.Errorf("install %s: %w", runtimeSpec.name, err)
		}
		if err := os.WriteFile(versionFile, []byte(runtimeSpec.version+"\n"), 0o600); err != nil {
			return "", "", fmt.Errorf("write %s runtime version: %w", runtimeSpec.name, err)
		}
		_ = os.Remove(archive)
	}

	modelName, modelURL, modelSHA := "ggml-pusmogo-hu-q5_0.bin", whisperHungarianURL, whisperHungarianSHA
	modelDescription := "Hungarian high-accuracy model (about 574 MB)"
	if strings.HasPrefix(strings.ToLower(language), "en") {
		modelName, modelURL, modelSHA = "ggml-large-v3-turbo-q5_0.bin", whisperEnglishURL, whisperEnglishSHA
		modelDescription = "English high-accuracy model (about 574 MB)"
	}
	if !runtimeSpec.accelerated {
		// Large Whisper models are too slow for short push-to-talk clips on CPU.
		// Use the multilingual base Q5 model on CPU; keep the fine-tuned model
		// selected for CUDA, where it can be decoded with low latency.
		modelName = "ggml-base-q5_1.bin"
		modelURL = whisperFastCPUModelURL
		modelSHA = whisperFastCPUModelSHA
		modelDescription = "fast multilingual CPU model (about 60 MB; lower accuracy than the CUDA model)"
	}
	model := filepath.Join(modelDir, modelName)
	if !verifiedSpeechModel(model, modelSHA) {
		// An existing but invalid file has already failed one full hash pass;
		// remove it so downloadSpeechAsset does not hash it a second time.
		_ = os.Remove(model)
		_ = os.Remove(model + ".verified")
		if progress != nil {
			progress("Downloading " + modelDescription)
		}
		if err := downloadSpeechAsset(modelURL, model, modelSHA, progress); err != nil {
			return "", "", fmt.Errorf("download speech recognition model: %w", err)
		}
		cacheSpeechModelVerification(model, modelSHA)
	}
	return server, model, nil
}

func ensureSherpaAssets(dataDir, language string, progress speechAssetProgress) (string, string, string, string, error) {
	speechProvisionMu.Lock()
	defer speechProvisionMu.Unlock()

	root := filepath.Join(dataDir, "speech")
	cache := filepath.Join(root, "downloads")
	// Keep the runtime isolated from the previous shared-MD installation.
	// The shared-MT release has no external MSVC runtime dependency.
	extractDir := filepath.Join(root, "sherpa-runtime-mt-unpacked")
	runtimeDir := filepath.Join(root, "sherpa-runtime-mt")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", "", "", "", fmt.Errorf("create speech asset directory: %w", err)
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
			progress("Downloading offline speech synthesis engine (Sherpa-ONNX shared-MT)")
		}
		archive := filepath.Join(cache, "sherpa-onnx-runtime.tar.bz2")
		if err := downloadSpeechAsset(sherpaRuntimeURL, archive, sherpaRuntimeSHA, progress); err != nil {
			return "", "", "", "", fmt.Errorf("download Sherpa-ONNX runtime: %w", err)
		}
		if err := os.RemoveAll(extractDir); err != nil {
			return "", "", "", "", fmt.Errorf("clean previous Sherpa-ONNX extraction: %w", err)
		}
		if err := extractTarBz2(archive, extractDir); err != nil {
			return "", "", "", "", fmt.Errorf("extract Sherpa-ONNX runtime: %w", err)
		}
		if err := os.RemoveAll(runtimeDir); err != nil {
			return "", "", "", "", fmt.Errorf("replace previous Sherpa-ONNX runtime: %w", err)
		}
		if err := copySherpaRuntime(extractDir, runtimeDir); err != nil {
			return "", "", "", "", fmt.Errorf("install Sherpa-ONNX runtime: %w", err)
		}
		if err := os.WriteFile(versionFile, []byte(runtimeVersion+"\n"), 0o600); err != nil {
			return "", "", "", "", fmt.Errorf("write Sherpa-ONNX runtime version: %w", err)
		}
		_ = os.Remove(archive)
	}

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

// verifiedSpeechModel avoids re-hashing a large model on every utterance.
 // The SHA-256 is checked once, then the sidecar binds that verification to the
 // exact file size and modification timestamp. Any file replacement/change
 // causes a fresh full verification.
func verifiedSpeechModel(path, expectedSHA string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return false
	}
	marker := fmt.Sprintf("%s\n%d\n%d\n", expectedSHA, info.Size(), info.ModTime().UnixNano())
	if data, err := os.ReadFile(path + ".verified"); err == nil && string(data) == marker {
		return true
	}
	if !verifiedFile(path, expectedSHA) {
		return false
	}
	cacheSpeechModelVerification(path, expectedSHA)
	return true
}

func cacheSpeechModelVerification(path, expectedSHA string) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	marker := fmt.Sprintf("%s\n%d\n%d\n", expectedSHA, info.Size(), info.ModTime().UnixNano())
	_ = os.WriteFile(path + ".verified", []byte(marker), 0o600)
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
	reader   io.Reader
	total    int64
	read     int64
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

func installWhisperZip(archive, destination string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	if err := os.MkdirAll(destination, 0o700); err != nil {
		return err
	}

	foundCLI, foundServer := false, false
	for _, entry := range reader.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		marker := strings.LastIndex(strings.ToLower(name), "/release/")
		if marker >= 0 {
			name = name[marker+len("/release/"):]
		} else if strings.HasPrefix(strings.ToLower(name), "release/") {
			name = name[len("release/"):]
		} else {
			continue
		}
		base := filepath.Base(name)
		isCLI := strings.EqualFold(base, "whisper-cli.exe")
		isServer := strings.EqualFold(base, "whisper-server.exe")
		if !isCLI && !isServer && !strings.EqualFold(filepath.Ext(base), ".dll") {
			continue
		}
		if entry.FileInfo().IsDir() || strings.Contains(name, "..") {
			continue
		}
		source, err := entry.Open()
		if err != nil {
			return err
		}
		target := filepath.Join(destination, base)
		output, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
		if err != nil {
			_ = source.Close()
			return err
		}
		_, copyErr := io.Copy(output, source)
		closeOutErr := output.Close()
		closeInErr := source.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeOutErr != nil {
			return closeOutErr
		}
		if closeInErr != nil {
			return closeInErr
		}
		if isCLI {
			foundCLI = true
		}
		if isServer {
			foundServer = true
		}
	}
	if !foundCLI || !foundServer {
		return fmt.Errorf("whisper-cli.exe and whisper-server.exe are both required in the Release folder (found cli=%t server=%t)", foundCLI, foundServer)
	}
	return nil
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
		return fmt.Errorf(
			"Sherpa-ONNX shared runtime DLLs were not found in the runtime archive (c-api=%t cxx-api=%t onnxruntime=%t)",
			foundSherpaAPI, foundSherpaCXX, foundONNX,
		)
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


func (p *windowsPlatform) prepareSpeechAssets(announceStartup bool) {
	p.speechRefreshMu.Lock()
	defer p.speechRefreshMu.Unlock()
	if p.speechClosed.Load() {
		return
	}

	config := p.service.configSnapshot()
	recognitionLanguage := stringValue(nestedMap(config, "speechRecognition")["language"])
	if recognitionLanguage == "" {
		recognitionLanguage = "hu-HU"
	}
	ttsLanguage := stringValue(nestedMap(config, "feedback")["language"])
	if ttsLanguage == "" {
		ttsLanguage = "hu"
	}
	if err := p.ensureWhisperServer(recognitionLanguage); err != nil {
		p.service.log("Automatic speech recognition setup failed: "+err.Error(), "Error", false)
	} else {
		p.asrMu.Lock()
		activeModel := filepath.Base(p.whisperModel)
		activeRuntime := filepath.Base(filepath.Dir(p.whisperServer))
		p.asrMu.Unlock()
		p.service.log(fmt.Sprintf(
			"Speech recognition is ready (%s; backend=%s; model=%s)",
			recognitionLanguage, activeRuntime, activeModel,
		), "Info", false)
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
