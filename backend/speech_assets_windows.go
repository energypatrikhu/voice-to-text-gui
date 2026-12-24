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
	"sync"
	"syscall"
	"time"
)

const (
	whisperRuntimeURL = "https://github.com/ggml-org/whisper.cpp/releases/download/b5454/whisper-bin-x64.zip"
	whisperRuntimeSHA = "6ba69e3482d7826214f90a6a9c84ca07782aec1e1d0c6a7c30c994fd5d816ccb"

	whisperHungarianURL = "https://huggingface.co/vatsonai/pusmogo-hu-001/resolve/main/ggml-pusmogo-hu-q5_0.bin"
	whisperHungarianSHA = "29a3c2a308a663f8d432d62225f41dfd6e10f79ed7856728eea18f7cdaf0b953"
	whisperEnglishURL   = "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-large-v3-turbo-q5_0.bin"
	whisperEnglishSHA   = "394221709cd5ad1f40c46e6031ca61bce88931e6e088c188294c6d5a55ffa7e2"

	sherpaRuntimeURL = "https://github.com/k2-fsa/sherpa-onnx/releases/download/v1.13.8/sherpa-onnx-v1.13.8-win-x64-static-MD-Release.tar.bz2"
	sherpaRuntimeSHA = "c4547b0fdf93a266d241c4d28dbb55a70a8e64804e1d5eee77412bd0f3d93f6f"
)

var speechProvisionMu sync.Mutex

type speechAssetProgress func(string)

func ensureWhisperAssets(dataDir, language string, progress speechAssetProgress) (string, string, error) {
	speechProvisionMu.Lock()
	defer speechProvisionMu.Unlock()

	root := filepath.Join(dataDir, "speech")
	cache := filepath.Join(root, "downloads")
	modelDir := filepath.Join(root, "models")
	runtimeDir := filepath.Join(root, "whisper")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", "", fmt.Errorf("create speech asset directory: %w", err)
	}
	if err := os.MkdirAll(modelDir, 0o700); err != nil {
		return "", "", fmt.Errorf("create speech model directory: %w", err)
	}

	bin := filepath.Join(runtimeDir, "whisper-cli.exe")
	if _, err := os.Stat(bin); err != nil {
		if progress != nil {
			progress("Downloading speech recognition engine (whisper.cpp)")
		}
		archive := filepath.Join(cache, "whisper-bin-x64.zip")
		if err := downloadSpeechAsset(whisperRuntimeURL, archive, whisperRuntimeSHA, progress); err != nil {
			return "", "", fmt.Errorf("download whisper.cpp: %w", err)
		}
		if err := installWhisperZip(archive, runtimeDir); err != nil {
			return "", "", fmt.Errorf("install whisper.cpp: %w", err)
		}
		_ = os.Remove(archive)
	}

	modelName, modelURL, modelSHA := "ggml-pusmogo-hu-q5_0.bin", whisperHungarianURL, whisperHungarianSHA
	if strings.HasPrefix(strings.ToLower(language), "en") {
		modelName, modelURL, modelSHA = "ggml-large-v3-turbo-q5_0.bin", whisperEnglishURL, whisperEnglishSHA
	}
	model := filepath.Join(modelDir, modelName)
	if !verifiedFile(model, modelSHA) {
		if progress != nil {
			progress("Downloading " + strings.ToUpper(language) + " speech recognition model (about 574 MB)")
		}
		if err := downloadSpeechAsset(modelURL, model, modelSHA, progress); err != nil {
			return "", "", fmt.Errorf("download speech recognition model: %w", err)
		}
	}
	return bin, model, nil
}

func ensureSherpaAssets(dataDir, language string, progress speechAssetProgress) (string, string, string, string, error) {
	speechProvisionMu.Lock()
	defer speechProvisionMu.Unlock()

	root := filepath.Join(dataDir, "speech")
	cache := filepath.Join(root, "downloads")
	runtimeDir := filepath.Join(root, "sherpa-runtime")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", "", "", "", fmt.Errorf("create speech asset directory: %w", err)
	}

	bin := filepath.Join(root, "sherpa-onnx-offline-tts.exe")
	if _, err := os.Stat(bin); err != nil {
		if progress != nil {
			progress("Downloading offline speech synthesis engine (Sherpa-ONNX)")
		}
		archive := filepath.Join(cache, "sherpa-onnx-runtime.tar.bz2")
		if err := downloadSpeechAsset(sherpaRuntimeURL, archive, sherpaRuntimeSHA, progress); err != nil {
			return "", "", "", "", fmt.Errorf("download Sherpa-ONNX runtime: %w", err)
		}
		if err := extractTarBz2(archive, runtimeDir); err != nil {
			return "", "", "", "", fmt.Errorf("extract Sherpa-ONNX runtime: %w", err)
		}
		if err := copySherpaRuntime(runtimeDir, root); err != nil {
			return "", "", "", "", fmt.Errorf("install Sherpa-ONNX runtime: %w", err)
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
	return bin, model, tokens, data, nil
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
	found := false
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
		if !strings.EqualFold(base, "whisper-cli.exe") && !strings.EqualFold(filepath.Ext(base), ".dll") {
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
		if strings.EqualFold(base, "whisper-cli.exe") {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("whisper-cli.exe was not found in the Release folder of the downloaded archive")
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

func copySherpaRuntime(runtimeDir, destination string) error {
	var executable string
	var dlls []string
	err := filepath.WalkDir(runtimeDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".exe":
			if strings.EqualFold(entry.Name(), "sherpa-onnx-offline-tts.exe") {
				executable = path
			}
		case ".dll":
			dlls = append(dlls, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if executable == "" {
		return fmt.Errorf("sherpa-onnx-offline-tts.exe not found in runtime archive")
	}
	if err := copyFile(executable, filepath.Join(destination, "sherpa-onnx-offline-tts.exe")); err != nil {
		return err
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


func (p *windowsPlatform) prepareSpeechAssets() {
	config := p.service.configSnapshot()
	recognitionLanguage := stringValue(nestedMap(config, "speechRecognition")["language"])
	if recognitionLanguage == "" {
		recognitionLanguage = "hu-HU"
	}
	ttsLanguage := stringValue(nestedMap(config, "feedback")["language"])
	if ttsLanguage == "" {
		ttsLanguage = "hu"
	}
	progress := func(message string) {
		p.service.log("Speech assets: "+message, "Info", false)
	}

	if _, _, err := ensureWhisperAssets(p.service.dataDir, recognitionLanguage, progress); err != nil {
		p.service.log("Automatic speech recognition setup failed: "+err.Error(), "Error", false)
	} else {
		p.service.log("Speech recognition is ready ("+recognitionLanguage+")", "Info", false)
	}
	if _, _, _, _, err := ensureSherpaAssets(p.service.dataDir, ttsLanguage, progress); err != nil {
		p.service.log("Automatic speech synthesis setup failed: "+err.Error(), "Error", false)
	} else {
		p.service.log("Speech synthesis is ready ("+ttsLanguage+")", "Info", false)
	}
}
