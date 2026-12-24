//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"

)

func TestWriteWAVRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "roundtrip.wav")
	samples := []float32{0, 0.5, -0.5, 0.25}

	if err := writeWAV(path, samples, 16000); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	rate, channels, pcm, err := parsePCM16WAV(data)
	if err != nil {
		t.Fatal(err)
	}
	if rate != 16000 || channels != 1 {
		t.Fatalf("decoded format = %d Hz / %d channels, want 16000 Hz / 1 channel", rate, channels)
	}
	if len(pcm) != len(samples)*2 {
		t.Fatalf("decoded PCM length = %d, want %d", len(pcm), len(samples)*2)
	}
}

func TestKeyNameModifiers(t *testing.T) {
	tests := []struct {
		code uint32
		want string
	}{
		{0xA2, "ctrl"},
		{0xA3, "ctrl"},
		{0xA0, "shift"},
		{0xA1, "shift"},
		{0xA4, "alt"},
		{0xA5, "alt"},
		{0x5B, "win"},
		{0x5C, "win"},
		{0x77, "f8"},
		{0x90, "numLock"},
		{0x91, "scrollLock"},
		{0x2C, "printScreen"},
		{0x13, "pauseBreak"},
	}
	for _, test := range tests {
		if got := keyName(test.code, 0); got != test.want {
			t.Errorf("keyName(%d) = %q, want %q", test.code, got, test.want)
		}
	}
}

func TestMatchShortcutUsesOriginalKeyNames(t *testing.T) {
	input := map[string]any{
		"keyboardShortcuts": []any{
			map[string]any{
				"outputPrefix": "teszt",
				"shortcut": []any{"win", "pageUp", "capsLock"},
			},
		},
	}

	matched, prefix := matchShortcut(input, map[string]bool{
		"win": true, "pageUp": true, "capsLock": true,
	})
	if !matched || prefix != "teszt" {
		t.Fatalf("matchShortcut() = (%t, %q), want (true, teszt)", matched, prefix)
	}

	matched, _ = matchShortcut(input, map[string]bool{
		"win": true, "pageup": true, "capslock": true,
	})
	if matched {
		t.Fatal("shortcut matching should preserve the original key-name casing")
	}
}

func TestMouseKey(t *testing.T) {
	tests := []struct {
		name    string
		message uint32
		data    uint32
		wantKey string
		wantDown bool
	}{
		{name: "left down", message: 0x0201, wantKey: "mouse1", wantDown: true},
		{name: "right up", message: 0x0205, wantKey: "mouse2", wantDown: false},
		{name: "middle down", message: 0x0207, wantKey: "mouse3", wantDown: true},
		{name: "x1 down", message: 0x020B, data: 1 << 16, wantKey: "mouse4", wantDown: true},
		{name: "x2 up", message: 0x020C, data: 2 << 16, wantKey: "mouse5", wantDown: false},
	}
	for _, test := range tests {
		event := mouseHookEvent{Message: test.message, MouseData: test.data}
		key, down, ok := mouseKey(event)
		if !ok || key != test.wantKey || down != test.wantDown {
			t.Errorf("%s: mouseKey() = (%q, %t, %t)", test.name, key, down, ok)
		}
	}
}

func TestDetectWhisperBackend(t *testing.T) {
	cudaLog := `ggml_cuda_init: found 1 CUDA devices (Total VRAM: 12281 MiB):
  Device 0: NVIDIA GeForce RTX 4070, compute capability 8.9, VMM: yes
whisper_backend_init_gpu: using CUDA0 backend`
	backend, device := detectWhisperBackend(cudaLog)
	if backend != "CUDA" {
		t.Fatalf("backend = %q, want CUDA", backend)
	}
	if device != "NVIDIA GeForce RTX 4070" {
		t.Fatalf("device = %q, want NVIDIA GeForce RTX 4070", device)
	}

	cpuLog := `load_backend: loaded CPU backend from whisper-cpu.dll
whisper_init_with_params_no_state: use gpu = 0`
	backend, device = detectWhisperBackend(cpuLog)
	if backend != "CPU" || device != "CPU" {
		t.Fatalf("CPU log detected as backend=%q device=%q", backend, device)
	}
}
