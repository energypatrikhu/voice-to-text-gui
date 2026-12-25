//go:build windows

package main

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

func TestWhisperServerArgumentsOmitUnsupportedNoContextFlag(t *testing.T) {
	args := whisperServerArguments("model.bin", 4, 12345, false)
	for _, arg := range args {
		if arg == "-nc" || arg == "--no-context" {
			t.Fatalf("v1.9.6 whisper-server parser does not accept %q", arg)
		}
	}

	cpuArgs := whisperServerArguments("model.bin", 4, 12345, true)
	foundNoGPU := false
	for _, arg := range cpuArgs {
		if arg == "-ng" {
			foundNoGPU = true
			break
		}
	}
	if !foundNoGPU {
		t.Fatal("CPU fallback arguments must include -ng")
	}
}

func TestEncodeWhisperWAV(t *testing.T) {
	wav, err := encodeWhisperWAV([]float32{-1, 0, 1})
	if err != nil {
		t.Fatalf("encodeWhisperWAV returned an error: %v", err)
	}
	if len(wav) != 50 {
		t.Fatalf("unexpected WAV length: got %d, want 50", len(wav))
	}
	if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || string(wav[36:40]) != "data" {
		t.Fatal("WAV header is invalid")
	}
	if got := binary.LittleEndian.Uint32(wav[24:28]); got != 16000 {
		t.Fatalf("sample rate = %d, want 16000", got)
	}
	if got := binary.LittleEndian.Uint16(wav[20:22]); got != 1 {
		t.Fatalf("audio format = %d, want PCM (1)", got)
	}
	if got := int16(binary.LittleEndian.Uint16(wav[44:46])); got != -32768 {
		t.Fatalf("first PCM sample = %d, want -32768", got)
	}
	if got := int16(binary.LittleEndian.Uint16(wav[46:48])); got != 0 {
		t.Fatalf("second PCM sample = %d, want 0", got)
	}
	if got := int16(binary.LittleEndian.Uint16(wav[48:50])); got != 32767 {
		t.Fatalf("third PCM sample = %d, want 32767", got)
	}
}

func TestEncodeWhisperWAVSanitizesNonFiniteAndClamps(t *testing.T) {
	wav, err := encodeWhisperWAV([]float32{float32(math.NaN()), float32(math.Inf(1)), -2, 2})
	if err != nil {
		t.Fatalf("encodeWhisperWAV returned an error: %v", err)
	}
	values := []int16{
		int16(binary.LittleEndian.Uint16(wav[44:46])),
		int16(binary.LittleEndian.Uint16(wav[46:48])),
		int16(binary.LittleEndian.Uint16(wav[48:50])),
		int16(binary.LittleEndian.Uint16(wav[50:52])),
	}
	want := []int16{0, 0, -32768, 32767}
	for i := range want {
		if values[i] != want[i] {
			t.Fatalf("PCM sample %d = %d, want %d", i, values[i], want[i])
		}
	}
}

func TestWhisperServerBackendReportsVulkanWhenModelWeightsUseVulkan(t *testing.T) {
	output := `whisper_backend_init_gpu: using Vulkan0 backend
whisper_model_load:  Vulkan0 total size = 512.28 MB
whisper_model_load:       CPU total size =  64.13 MB`

	if got := whisperServerBackend(output); got != "Vulkan" {
		t.Fatalf("whisperServerBackend() = %q, want Vulkan", got)
	}
}

func TestWhisperServerBackendReportsCPUWithoutVulkanModelWeights(t *testing.T) {
	tests := map[string]string{
		"no GPU found": `whisper_backend_init_gpu: no GPU found
whisper_model_load:       CPU total size = 512.28 MB`,
		"Vulkan initialization failed": `whisper_backend_init_gpu: using Vulkan0 backend
whisper_backend_init_gpu: failed to initialize Vulkan0 backend
whisper_model_load:       CPU total size = 512.28 MB`,
		"zero-sized Vulkan allocation": `whisper_model_load:  Vulkan0 total size =   0.00 MB
whisper_model_load:       CPU total size = 512.28 MB`,
		"Vulkan device only": `ggml_vulkan: 0 = Test GPU (driver)
whisper_backend_init_gpu: no GPU found
whisper_model_load:       CPU total size = 512.28 MB`,
	}

	for name, output := range tests {
		t.Run(name, func(t *testing.T) {
			if got := whisperServerBackend(output); got != "CPU" {
				t.Fatalf("whisperServerBackend() = %q, want CPU", got)
			}
		})
	}
}

func TestWhisperInitialPromptUsesConfiguredPhrases(t *testing.T) {
	got := whisperInitialPrompt([]string{"  Patrik  ", "Voice to Text", "Patrik"})
	if !strings.Contains(got, "Patrik") || !strings.Contains(got, "Voice to Text") {
		t.Fatalf("prompt does not contain configured phrases: %q", got)
	}
	if strings.Count(got, "Patrik") != 1 {
		t.Fatalf("duplicate phrase was not removed: %q", got)
	}
}

func TestWhisperInitialPromptIgnoresEmptyAndControlOnlyPhrases(t *testing.T) {
	if got := whisperInitialPrompt([]string{"", "  ", "\n\t"}); got != "" {
		t.Fatalf("empty phrases should not produce a prompt, got %q", got)
	}
}

func TestWhisperInitialPromptIsBounded(t *testing.T) {
	got := whisperInitialPrompt([]string{strings.Repeat("á", 1200)})
	if len([]rune(got)) > 800 {
		t.Fatalf("prompt has %d runes, want at most 800", len([]rune(got)))
	}
}
