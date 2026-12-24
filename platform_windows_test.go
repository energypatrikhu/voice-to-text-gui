//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/moutend/go-hook/pkg/types"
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
		code types.VKCode
		want string
	}{
		{types.VK_LCONTROL, "ctrl"},
		{types.VK_RCONTROL, "ctrl"},
		{types.VK_LSHIFT, "shift"},
		{types.VK_RSHIFT, "shift"},
		{types.VK_LMENU, "alt"},
		{types.VK_RMENU, "alt"},
		{types.VK_LWIN, "win"},
		{types.VK_RWIN, "win"},
		{types.VK_F8, "f8"},
	}
	for _, test := range tests {
		if got := keyName(test.code); got != test.want {
			t.Errorf("keyName(%d) = %q, want %q", test.code, got, test.want)
		}
	}
}

func TestMouseKey(t *testing.T) {
	tests := []struct {
		name    string
		message types.Message
		data    uint32
		wantKey string
		wantDown bool
	}{
		{name: "left down", message: types.WM_LBUTTONDOWN, wantKey: "mouse1", wantDown: true},
		{name: "right up", message: types.WM_RBUTTONUP, wantKey: "mouse2", wantDown: false},
		{name: "middle down", message: types.Message(0x0207), wantKey: "mouse3", wantDown: true},
		{name: "x1 down", message: types.Message(0x020B), data: 1 << 16, wantKey: "mouse4", wantDown: true},
		{name: "x2 up", message: types.Message(0x020C), data: 2 << 16, wantKey: "mouse5", wantDown: false},
	}
	for _, test := range tests {
		event := types.MouseEvent{Message: test.message}
		event.MouseData = test.data
		key, down, ok := mouseKey(event)
		if !ok || key != test.wantKey || down != test.wantDown {
			t.Errorf("%s: mouseKey() = (%q, %t, %t)", test.name, key, down, ok)
		}
	}
}
