//go:build windows

package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	whisperModelName          = "ggml-hu-whisper-large-v3-turbo-finetuned-q5_0.bin"
	whisperModelRevision      = "329967f"
	whisperModelURL           = "https://huggingface.co/sarpba/whisper-hu-large-v3-turbo-finetuned-GGML/resolve/" + whisperModelRevision + "/" + whisperModelName
	whisperModelSHA256Prefix  = "c7aa76beaa6bc503"
	whisperModelSize    int64 = 574041195
)

var whisperRuntimeVersion = strings.TrimSpace(bundledWhisperRuntimeVersion)

func ensureWhisperASRAssets(dataDir string, progress speechAssetProgress) (string, string, error) {
	asrProvisionMu.Lock()
	defer asrProvisionMu.Unlock()

	root := filepath.Join(dataDir, "speech")
	modelDir := filepath.Join(root, "models")
	modelPath := filepath.Join(modelDir, whisperModelName)
	if err := os.MkdirAll(modelDir, 0o700); err != nil {
		return "", "", fmt.Errorf("create Whisper model directory: %w", err)
	}
	if !verifiedWhisperModel(modelPath) {
		if progress != nil {
			progress("Downloading Hungarian Whisper Large-v3 Turbo Q5_0 model (approximately 547 MiB)")
		}
		if err := downloadSpeechAsset(whisperModelURL, modelPath, whisperModelSHA256Prefix, progress); err != nil {
			return "", "", fmt.Errorf("download Hungarian Whisper model: %w", err)
		}
		if !verifiedWhisperModel(modelPath) {
			return "", "", fmt.Errorf("downloaded Whisper model failed size or SHA-256 verification")
		}
	}

	if whisperRuntimeVersion == "" {
		return "", "", fmt.Errorf("the embedded Whisper runtime version is missing; rerun scripts/prepare-native-runtime.ps1")
	}

	runtimeDir := filepath.Join(root, "whisper-runtime")
	if err := ensureBundledWhisperRuntime(runtimeDir); err != nil {
		return "", "", err
	}
	return runtimeDir, modelPath, nil
}

func verifiedWhisperModel(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() == whisperModelSize && verifiedFile(path, whisperModelSHA256Prefix)
}

func ensureBundledWhisperRuntime(runtimeDir string) error {
	versionPath := filepath.Join(runtimeDir, ".runtime-version")
	version, err := os.ReadFile(versionPath)
	if err == nil && strings.TrimSpace(string(version)) == whisperRuntimeVersion && completeWhisperRuntime(runtimeDir) {
		return nil
	}
	if len(bundledWhisperRuntime) == 0 {
		return fmt.Errorf("the bundled Whisper server runtime is missing; run scripts/prepare-native-runtime.ps1 before building the Windows application")
	}

	archive, err := zip.NewReader(bytes.NewReader(bundledWhisperRuntime), int64(len(bundledWhisperRuntime)))
	if err != nil {
		return fmt.Errorf("open bundled Whisper runtime archive: %w", err)
	}

	temporary := runtimeDir + ".installing"
	if err := os.RemoveAll(temporary); err != nil {
		return fmt.Errorf("clean previous Whisper runtime installation: %w", err)
	}
	if err := os.MkdirAll(temporary, 0o700); err != nil {
		return fmt.Errorf("create Whisper runtime installation directory: %w", err)
	}

	installed := make(map[string]bool)
	for _, file := range archive.File {
		if file.FileInfo().IsDir() {
			continue
		}

		name := filepath.Clean(filepath.FromSlash(file.Name))
		if name == "." || filepath.IsAbs(name) || name == ".." ||
			strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			_ = os.RemoveAll(temporary)
			return fmt.Errorf("unsafe path in bundled Whisper runtime: %q", file.Name)
		}

		base := filepath.Base(name)
		extension := strings.ToLower(filepath.Ext(base))
		keep := extension == ".dll" ||
			strings.EqualFold(base, "whisper-server.exe") ||
			strings.EqualFold(base, "LICENSE") ||
			strings.EqualFold(base, "LICENSE-SDL2.txt")
		if !keep {
			continue
		}

		key := strings.ToLower(base)
		if installed[key] {
			_ = os.RemoveAll(temporary)
			return fmt.Errorf("duplicate file in bundled Whisper runtime: %q", base)
		}
		installed[key] = true

		input, err := file.Open()
		if err != nil {
			_ = os.RemoveAll(temporary)
			return fmt.Errorf("open bundled runtime file %s: %w", file.Name, err)
		}
		destination := filepath.Join(temporary, base)
		output, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
		if err != nil {
			_ = input.Close()
			_ = os.RemoveAll(temporary)
			return fmt.Errorf("create bundled runtime file %s: %w", base, err)
		}

		_, copyErr := io.Copy(output, input)
		closeOutErr := output.Close()
		closeInErr := input.Close()
		if err := firstError(copyErr, closeOutErr, closeInErr); err != nil {
			_ = os.RemoveAll(temporary)
			return fmt.Errorf("install bundled runtime file %s: %w", base, err)
		}
	}

	if !completeWhisperRuntime(temporary) {
		_ = os.RemoveAll(temporary)
		return fmt.Errorf("bundled Whisper runtime is incomplete (required: whisper-server, Whisper/GGML/Vulkan/SDL2 DLLs, CPU backend, and licences)")
	}
	if err := os.WriteFile(filepath.Join(temporary, ".runtime-version"), []byte(whisperRuntimeVersion+"\n"), 0o600); err != nil {
		_ = os.RemoveAll(temporary)
		return fmt.Errorf("write Whisper runtime version: %w", err)
	}
	if err := os.RemoveAll(runtimeDir); err != nil {
		_ = os.RemoveAll(temporary)
		return fmt.Errorf("replace previous Whisper runtime: %w", err)
	}
	if err := os.Rename(temporary, runtimeDir); err != nil {
		_ = os.RemoveAll(temporary)
		return fmt.Errorf("activate Whisper runtime: %w", err)
	}
	return nil
}

func completeWhisperRuntime(runtimeDir string) bool {
	for _, name := range []string{
		"whisper-server.exe",
		"whisper.dll",
		"ggml.dll",
		"ggml-base.dll",
		"ggml-vulkan.dll",
		"SDL2.dll",
		"LICENSE",
		"LICENSE-SDL2.txt",
	} {
		info, err := os.Stat(filepath.Join(runtimeDir, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
	}

	cpuBackends, err := filepath.Glob(filepath.Join(runtimeDir, "ggml-cpu-*.dll"))
	if err != nil {
		return false
	}
	for _, path := range cpuBackends {
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return true
		}
	}
	return false
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
