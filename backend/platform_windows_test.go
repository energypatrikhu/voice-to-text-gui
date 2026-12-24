//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"unicode/utf16"
)

func TestSherpaASRDecodeMethodOffsetMatchesV204ABI(t *testing.T) {
	// Sherpa-ONNX v2.0.4 adds two fields to OfflineModelConfig. This moves
	// OfflineRecognizerConfig.decoding_method to byte 544 on Windows x64.
	if sherpaASRDecodingMethodOffset != 544 {
		t.Fatalf("v2.0.4 decoding_method offset = %d, want 544", sherpaASRDecodingMethodOffset)
	}
}

func TestSherpaASRLanguageName(t *testing.T) {
	tests := map[string]string{
		"hu-HU": "Hungarian", "hu": "Hungarian",
		"en-US": "English", "en-GB": "English",
		"": "", "de-DE": "",
	}
	for locale, want := range tests {
		if got := sherpaASRLanguageName(locale); got != want {
			t.Errorf("sherpaASRLanguageName(%q) = %q, want %q", locale, got, want)
		}
	}
}

func TestMissingSherpaCUDADependenciesAreReported(t *testing.T) {
	missing := missingSherpaCUDADependencies([]string{t.TempDir()})
	if len(missing) == 0 || missing[0] != "cublasLt64_12.dll" {
		t.Fatalf("missing dependencies = %v, want first missing DLL cublasLt64_12.dll", missing)
	}
}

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


func TestMergeSherpaChunksRemovesOverlap(t *testing.T) {
	got := mergeSherpaChunks([]string{"ez egy rövid mondat", "rövid mondat folytatása"})
	if got != "ez egy rövid mondat folytatása" {
		t.Fatalf("merged transcript = %q", got)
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


type recordedInterceptionStroke struct {
	code  uint16
	state uint16
}

type recordingInterceptionSender struct {
	strokes []recordedInterceptionStroke
}

func (sender *recordingInterceptionSender) SendKey(code, state uint16) error {
	sender.strokes = append(sender.strokes, recordedInterceptionStroke{code: code, state: state})
	return nil
}

func TestNormalizeInterceptionTypingDelay(t *testing.T) {
	tests := []struct {
		name string
		input time.Duration
		want time.Duration
	}{
		{name: "animation disabled", input: 0, want: interceptionMinimumTypingDelay},
		{name: "negative delay", input: -time.Millisecond, want: interceptionMinimumTypingDelay},
		{name: "configured animation delay", input: 50 * time.Millisecond, want: 50 * time.Millisecond},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := normalizeInterceptionTypingDelay(test.input); got != test.want {
				t.Fatalf("normalizeInterceptionTypingDelay(%s) = %s, want %s", test.input, got, test.want)
			}
		})
	}
}

func TestSendInterceptionStrokesKeepsShiftHeldForSpacedText(t *testing.T) {
	sender := &recordingInterceptionSender{}
	for _, character := range "Seven days!" {
		strokes, err := interceptionStrokesForRune(character)
		if err != nil {
			t.Fatalf("map %q: %v", character, err)
		}
		if err := sendInterceptionStrokes(sender, strokes, 0, 0); err != nil {
			t.Fatalf("send %q: %v", character, err)
		}
	}

	if len(sender.strokes) < 4 {
		t.Fatalf("recorded only %d strokes", len(sender.strokes))
	}
	got := sender.strokes[len(sender.strokes)-4:]
	want := []recordedInterceptionStroke{
		{code: 0x2A, state: interceptionKeyDown},
		{code: 0x05, state: interceptionKeyDown},
		{code: 0x05, state: interceptionKeyUp},
		{code: 0x2A, state: interceptionKeyUp},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("final Interception strokes = %#v, want %#v", got, want)
	}
	if before := sender.strokes[len(sender.strokes)-5]; before.code != 0x1F || before.state != interceptionKeyUp {
		t.Fatalf("character before ! ended with stroke %+v, want final 's' key-up", before)
	}
}
