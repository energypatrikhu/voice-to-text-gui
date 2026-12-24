package main

import (
	"fmt"
	"reflect"
	"testing"
	"unsafe"
)

type recordingInterceptionStrokeSender struct {
	calls   int
	batches [][]interceptionKeyboardStroke
}

type failingInterceptionStrokeSender struct {
	calls      int
	failOnCall map[int]error
	batches    [][]interceptionKeyboardStroke
}

func (sender *failingInterceptionStrokeSender) SendStrokes(strokes []interceptionKeyboardStroke) error {
	sender.calls++
	sender.batches = append(sender.batches, append([]interceptionKeyboardStroke(nil), strokes...))
	return sender.failOnCall[sender.calls]
}

func (sender *recordingInterceptionStrokeSender) SendStrokes(strokes []interceptionKeyboardStroke) error {
	sender.calls++
	sender.batches = append(sender.batches, append([]interceptionKeyboardStroke(nil), strokes...))
	return nil
}

func TestInterceptionKeyboardStrokeMatchesNativeABI(t *testing.T) {
	if got := unsafe.Sizeof(interceptionKeyboardStroke{}); got != 8 {
		t.Fatalf("InterceptionKeyStroke size = %d, want 8 bytes", got)
	}
}

func TestInterceptionRuneMappingsUseScanCodesAndStateFlags(t *testing.T) {
	tests := []struct {
		name string
		char rune
		want []interceptionKeyboardStroke
	}{
		{name: "plain letter", char: 'a', want: []interceptionKeyboardStroke{{Code: 0x1E, State: interceptionKeyDown}, {Code: 0x1E, State: interceptionKeyUp}}},
		{name: "uppercase letter", char: 'A', want: []interceptionKeyboardStroke{{Code: 0x2A, State: 0}, {Code: 0x1E, State: 0}, {Code: 0x2A, State: 1}, {Code: 0x1E, State: 1}}},
		{name: "Hungarian accented letter", char: 'ő', want: []interceptionKeyboardStroke{{Code: 0x1A, State: 0}, {Code: 0x1A, State: 1}}},
		{name: "uppercase Hungarian accented letter", char: 'Ő', want: []interceptionKeyboardStroke{{Code: 0x2A, State: 0}, {Code: 0x1A, State: 0}, {Code: 0x2A, State: 1}, {Code: 0x1A, State: 1}}},
		{name: "exclamation uses Shift plus physical 4", char: '!', want: []interceptionKeyboardStroke{{Code: 0x2A, State: 0}, {Code: 0x05, State: 0}, {Code: 0x2A, State: 1}, {Code: 0x05, State: 1}}},
		{name: "AltGr at sign uses E0 state", char: '@', want: []interceptionKeyboardStroke{{Code: 0x38, State: 2}, {Code: 0x2F, State: 0}, {Code: 0x38, State: 3}, {Code: 0x2F, State: 1}}},
		{name: "AltGr euro uses E0 state", char: '€', want: []interceptionKeyboardStroke{{Code: 0x38, State: 2}, {Code: 0x16, State: 0}, {Code: 0x38, State: 3}, {Code: 0x16, State: 1}}},
		{name: "space", char: ' ', want: []interceptionKeyboardStroke{{Code: 0x39, State: 0}, {Code: 0x39, State: 1}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := interceptionStrokesForRune(test.char)
			if err != nil {
				t.Fatalf("unexpected mapping error: %v", err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("got %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestInterceptionNamedKeysUseE0StateFlags(t *testing.T) {
	tests := []struct { key string; code uint16 }{
		{key: "pagedown", code: 0x51},
		{key: "arrowleft", code: 0x4B},
		{key: "numpaddivide", code: 0x35},
		{key: "rctrl", code: 0x1D},
		{key: "altgr", code: 0x38},
	}
	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			got, err := interceptionStrokesForKey(test.key)
			if err != nil { t.Fatal(err) }
			want := []interceptionKeyboardStroke{{Code: test.code, State: 2}, {Code: test.code, State: 3}}
			if !reflect.DeepEqual(got, want) { t.Fatalf("got %#v, want %#v", got, want) }
		})
	}
}

func TestInterceptionNamedKeys(t *testing.T) {
	tests := []struct { key string; want []interceptionKeyboardStroke }{
		{key: "f8", want: []interceptionKeyboardStroke{{Code: 0x42, State: 0}, {Code: 0x42, State: 1}}},
		{key: "enter", want: []interceptionKeyboardStroke{{Code: 0x1C, State: 0}, {Code: 0x1C, State: 1}}},
		{key: "pageup", want: []interceptionKeyboardStroke{{Code: 0x49, State: 2}, {Code: 0x49, State: 3}}},
	}
	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			got, err := interceptionStrokesForKey(test.key)
			if err != nil { t.Fatal(err) }
			if !reflect.DeepEqual(got, test.want) { t.Fatalf("got %#v, want %#v", got, test.want) }
		})
	}
}

func TestInterceptionPrintScreenUsesE0State(t *testing.T) {
	for _, key := range []string{"printscreen", "prtsc"} {
		strokes, err := interceptionStrokesForKey(key)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		want := []interceptionKeyboardStroke{
			{Code: 0x37, State: interceptionKeyE0},
			{Code: 0x37, State: interceptionKeyE0 | interceptionKeyUp},
		}
		if !reflect.DeepEqual(strokes, want) {
			t.Errorf("%s strokes = %#v, want %#v", key, strokes, want)
		}
	}
}

func TestInterceptionPauseBreakIsNotMappedAsCtrl(t *testing.T) {
	for _, key := range []string{"pause", "pausebreak"} {
		if _, err := interceptionStrokesForKey(key); err == nil {
			t.Errorf("%s unexpectedly mapped to a normal scan code", key)
		}
	}
}

func TestInterceptionPartialBatchReleasesOnlyOutstandingKeys(t *testing.T) {
	strokes, err := interceptionStrokesForRune('A')
	if err != nil {
		t.Fatal(err)
	}

	// Shift-down, A-down were written; both still need a release.
	got := interceptionKeyUpsForSentPrefix(strokes, 2)
	want := []interceptionKeyboardStroke{
		{Code: 0x1E, State: interceptionKeyUp, Information: interceptionSyntheticInputTag},
		{Code: 0x2A, State: interceptionKeyUp, Information: interceptionSyntheticInputTag},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("partial batch releases = %#v, want %#v", got, want)
	}

	// If Shift-up was also written, only A remains pressed.
	got = interceptionKeyUpsForSentPrefix(strokes, 3)
	want = []interceptionKeyboardStroke{
		{Code: 0x1E, State: interceptionKeyUp, Information: interceptionSyntheticInputTag},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("modifier cleanup = %#v, want %#v", got, want)
	}
	if got = interceptionKeyUpsForSentPrefix(strokes, 0); len(got) != 0 {
		t.Fatalf("zero written strokes should need no cleanup: %#v", got)
	}
}

func TestInterceptionPartialRepeatedKeyBatchReleasesOnce(t *testing.T) {
	strokes, err := interceptionStrokesForText("aa")
	if err != nil {
		t.Fatal(err)
	}

	// The first 'a' is complete; the second key-down was written but its
	// key-up was not. Recovery must emit exactly one key-up.
	got := interceptionKeyUpsForSentPrefix(strokes, 3)
	want := []interceptionKeyboardStroke{
		{Code: 0x1E, State: interceptionKeyUp, Information: interceptionSyntheticInputTag},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repeated-key cleanup = %#v, want %#v", got, want)
	}
}

func TestApplicationSyntheticInputTag(t *testing.T) {
	if !isApplicationSyntheticInput(uintptr(interceptionSyntheticInputTag)) {
		t.Fatal("application input tag was not recognized")
	}
	if isApplicationSyntheticInput(0) || isApplicationSyntheticInput(0x1234) {
		t.Fatal("unrelated input should not be classified as application output")
	}
}

func TestInterceptionTextSendsSeparatePressAndReleasePhases(t *testing.T) {
	sender := &recordingInterceptionStrokeSender{}
	if err := sendInterceptionText(sender, "aA!@", 0); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 8 || len(sender.batches) != 8 {
		t.Fatalf("native send calls = %d, want two phases per character (8)", sender.calls)
	}

	for i, character := range []rune("aA!@") {
		strokes, err := interceptionStrokesForRune(character)
		if err != nil {
			t.Fatal(err)
		}
		phaseLength := len(strokes) / 2
		if !reflect.DeepEqual(sender.batches[i*2], strokes[:phaseLength]) {
			t.Errorf("character %q key-down phase = %#v, want %#v", character, sender.batches[i*2], strokes[:phaseLength])
		}
		if !reflect.DeepEqual(sender.batches[i*2+1], strokes[phaseLength:]) {
			t.Errorf("character %q key-up phase = %#v, want %#v", character, sender.batches[i*2+1], strokes[phaseLength:])
		}
	}
}

func TestInterceptionUnsupportedRune(t *testing.T) {
	if _, err := interceptionStrokesForRune('😀'); err == nil { t.Fatal("expected unmapped rune to return an error") }
	if _, err := interceptionStrokesForKey("not-a-key"); err == nil { t.Fatal("expected unsupported key to return an error") }
}

func TestInterceptionTextAttemptsModifierReleaseWhenKeyDownFails(t *testing.T) {
	strokes, err := interceptionStrokesForRune('A')
	if err != nil {
		t.Fatal(err)
	}
	phaseLength := len(strokes) / 2
	sender := &failingInterceptionStrokeSender{
		failOnCall: map[int]error{1: fmt.Errorf("simulated key-down failure")},
	}

	err = sendInterceptionText(sender, "A", 0)
	if err == nil {
		t.Fatal("expected key-down failure")
	}
	if sender.calls != 2 {
		t.Fatalf("native send calls = %d, want failed key-down plus release attempt", sender.calls)
	}
	if !reflect.DeepEqual(sender.batches[1], strokes[phaseLength:]) {
		t.Fatalf("release attempt = %#v, want %#v", sender.batches[1], strokes[phaseLength:])
	}
}

func TestInterceptionTextRetriesReleaseWhenKeyUpFails(t *testing.T) {
	strokes, err := interceptionStrokesForRune('@')
	if err != nil {
		t.Fatal(err)
	}
	phaseLength := len(strokes) / 2
	sender := &failingInterceptionStrokeSender{
		failOnCall: map[int]error{2: fmt.Errorf("simulated key-up failure")},
	}

	err = sendInterceptionText(sender, "@", 0)
	if err == nil {
		t.Fatal("expected key-up failure")
	}
	if sender.calls != 3 {
		t.Fatalf("native send calls = %d, want down, failed up, and release retry", sender.calls)
	}
	if !reflect.DeepEqual(sender.batches[2], strokes[phaseLength:]) {
		t.Fatalf("release retry = %#v, want %#v", sender.batches[2], strokes[phaseLength:])
	}
}
