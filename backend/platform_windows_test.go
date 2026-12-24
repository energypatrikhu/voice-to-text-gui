//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf16"
)

func TestWhisperASRLanguageCodeIsHungarian(t *testing.T) {
	for _, locale := range []string{"hu-HU", "hu", "Hungarian", "en-US", "en-GB", "", "de-DE"} {
		if got := whisperASRLanguageCode(locale); got != "hu" {
			t.Errorf("whisperASRLanguageCode(%q) = %q, want hu", locale, got)
		}
	}
}

func TestSHA256DigestPrefix(t *testing.T) {
	digest := sha256.Sum256([]byte("voice-to-text model"))
	full := hex.EncodeToString(digest[:])
	if !sha256Matches(digest[:], full) {
		t.Fatal("full SHA-256 digest should match")
	}
	if !sha256Matches(digest[:], full[:16]) {
		t.Fatal("published 16-character SHA-256 prefix should match")
	}
	if sha256Matches(digest[:], "0000000000000000") {
		t.Fatal("unrelated SHA-256 prefix should not match")
	}
}

func TestSpeechSignalLevels(t *testing.T) {
	peak, rms := speechSignalLevels([]float32{0, 0.5, -0.5, 0})
	if peak != 0.5 {
		t.Fatalf("peak = %f, want 0.5", peak)
	}
	if rms < 0.3535 || rms > 0.3536 {
		t.Fatalf("RMS = %f, want approximately 0.35355", rms)
	}
	peak, rms = speechSignalLevels([]float32{0, float32(math.NaN()), float32(math.Inf(1))})
	if peak != 0 || rms != 0 {
		t.Fatalf("non-finite samples produced peak=%f RMS=%f, want both zero", peak, rms)
	}
}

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

func TestKeyNameTracksPhysicalModifierSides(t *testing.T) {
	tests := []struct {
		name     string
		vk       uint32
		scanCode uint32
		flags    uint32
		want     string
	}{
		{name: "left Ctrl", vk: vkLControl, want: "lctrl"},
		{name: "right Ctrl", vk: vkRControl, want: "rctrl"},
		{name: "generic left Ctrl", vk: vkControl, want: "lctrl"},
		{name: "generic right Ctrl", vk: vkControl, flags: keyboardHookExtended, want: "rctrl"},
		{name: "left Shift", vk: vkLShift, want: "lshift"},
		{name: "right Shift", vk: vkRShift, want: "rshift"},
		{name: "generic right Shift", vk: vkShift, scanCode: 0x36, want: "rshift"},
		{name: "left Alt", vk: vkLMenu, want: "lalt"},
		{name: "right Alt", vk: vkRMenu, want: "ralt"},
		{name: "generic right Alt", vk: vkMenu, flags: keyboardHookExtended, want: "ralt"},
		{name: "left Win", vk: vkLWin, want: "lwin"},
		{name: "right Win", vk: vkRWin, want: "rwin"},
		{name: "F8", vk: 0x77, want: "f8"},
		{name: "Num Lock", vk: 0x90, want: "numLock"},
		{name: "Scroll Lock", vk: 0x91, want: "scrollLock"},
		{name: "Print Screen", vk: 0x2C, want: "printScreen"},
		{name: "Pause", vk: 0x13, want: "pauseBreak"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := keyName(test.vk, test.scanCode, test.flags); got != test.want {
				t.Errorf("keyName(%d, %d, %d) = %q, want %q", test.vk, test.scanCode, test.flags, got, test.want)
			}
		})
	}
}

func TestNormalizeShortcutKeyCollapsesModifierSidesOnly(t *testing.T) {
	tests := map[string]string{
		"lctrl": "ctrl", "rctrl": "ctrl",
		"lshift": "shift", "rshift": "shift",
		"lalt": "alt", "ralt": "alt",
		"lwin": "win", "rwin": "win",
		"pageUp": "pageUp",
	}
	for input, want := range tests {
		if got := normalizeShortcutKey(input); got != want {
			t.Errorf("normalizeShortcutKey(%q) = %q, want %q", input, got, want)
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
		"lwin": true, "pageUp": true, "capsLock": true,
	})
	if !matched || prefix != "teszt" {
		t.Fatalf("matchShortcut() = (%t, %q), want (true, teszt)", matched, prefix)
	}

	matched, _ = matchShortcut(input, map[string]bool{
		"rwin": true, "pageup": true, "capslock": true,
	})
	if matched {
		t.Fatal("shortcut matching should preserve the original key-name casing")
	}
}

func TestShortcutCaptureResetsActivationMatch(t *testing.T) {
	service := &DesktopService{config: defaultConfig()}
	platform := &windowsPlatform{
		service: service,
		pressed: make(map[string]bool),
		shortcutCapture: true,
		shortcutCaptureKeys: make(map[string]bool),
	}
	wasMatched := true
	var timer *time.Timer

	platform.handleInput("a", true, &wasMatched, &timer)
	if wasMatched {
		t.Fatal("shortcut capture left the previous activation match set")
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


func TestUnicodeKeyboardInputsUsesUTF16Pairs(t *testing.T) {
	text := "Árvíztűrő tükörfúrógép 😀"
	units := utf16.Encode([]rune(text))
	inputs := unicodeKeyboardInputs(text)
	if len(inputs) != len(units)*2 {
		t.Fatalf("got %d input events, want %d UTF-16 key events", len(inputs), len(units)*2)
	}

	for i, unit := range units {
		down := inputs[i*2]
		up := inputs[i*2+1]
		if down.VK != 0 || down.Scan != unit || down.Flags != keyeventUnicode {
			t.Errorf("UTF-16 unit %d key-down = %+v, want scan=%04X flags=KEYEVENTF_UNICODE", i, down, unit)
		}
		if up.VK != 0 || up.Scan != unit || up.Flags != keyeventUnicode|keyeventKeyup {
			t.Errorf("UTF-16 unit %d key-up = %+v, want scan=%04X flags=KEYEVENTF_UNICODE|KEYEVENTF_KEYUP", i, up, unit)
		}
	}
}

func TestUnicodeKeyboardInputsEmpty(t *testing.T) {
	if inputs := unicodeKeyboardInputs(""); len(inputs) != 0 {
		t.Fatalf("empty text produced %d keyboard events", len(inputs))
	}
}


func TestCollectShortcutCaptureKeysWaitsForFinalRelease(t *testing.T) {
	captured := make(map[string]bool)

	if got := collectShortcutCaptureKeys(captured, map[string]bool{"ctrl": true}, "ctrl", true); len(got) != 0 {
		t.Fatalf("modifier key-down prematurely completed capture: %v", got)
	}
	if got := collectShortcutCaptureKeys(captured, map[string]bool{"ctrl": true, "k": true}, "k", true); len(got) != 0 {
		t.Fatalf("second key-down prematurely completed capture: %v", got)
	}
	if got := collectShortcutCaptureKeys(captured, map[string]bool{"ctrl": true}, "k", false); len(got) != 0 {
		t.Fatalf("first key-up prematurely completed capture: %v", got)
	}

	got := collectShortcutCaptureKeys(captured, map[string]bool{}, "ctrl", false)
	want := []string{"ctrl", "k"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("completed capture = %v, want %v", got, want)
	}
}


func TestCollectShortcutCaptureKeysIgnoresPrimaryMouseButtons(t *testing.T) {
	captured := make(map[string]bool)

	if got := collectShortcutCaptureKeys(captured, map[string]bool{"mouse1": true}, "mouse1", true); len(got) != 0 {
		t.Fatalf("primary mouse button should not be captured: %v", got)
	}
	if got := collectShortcutCaptureKeys(captured, map[string]bool{}, "mouse1", false); len(got) != 0 {
		t.Fatalf("primary mouse button release should not create a shortcut: %v", got)
	}

	collectShortcutCaptureKeys(captured, map[string]bool{"mouse5": true}, "mouse5", true)
	got := collectShortcutCaptureKeys(captured, map[string]bool{}, "mouse5", false)
	if len(got) != 1 || got[0] != "mouse5" {
		t.Fatalf("side mouse button capture = %v, want [mouse5]", got)
	}
}

func TestShortcutCaptureNormalizesLeftAndRightModifiers(t *testing.T) {
	captured := make(map[string]bool)
	collectShortcutCaptureKeys(captured, map[string]bool{"lctrl": true}, "lctrl", true)
	collectShortcutCaptureKeys(captured, map[string]bool{"lctrl": true, "ralt": true}, "ralt", true)
	collectShortcutCaptureKeys(captured, map[string]bool{"lctrl": true}, "ralt", false)

	got := collectShortcutCaptureKeys(captured, map[string]bool{}, "lctrl", false)
	want := []string{"alt", "ctrl"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("captured modifiers = %v, want %v", got, want)
	}
}
