package main

import (
	"reflect"
	"testing"
	"unsafe"
)

type recordingInterceptionStrokeSender struct {
	calls   int
	batches [][]interceptionKeyboardStroke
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
		{name: "uppercase letter", char: 'A', want: []interceptionKeyboardStroke{{Code: 0x2A, State: 0}, {Code: 0x1E, State: 0}, {Code: 0x1E, State: 1}, {Code: 0x2A, State: 1}}},
		{name: "Hungarian accented letter", char: 'ő', want: []interceptionKeyboardStroke{{Code: 0x1A, State: 0}, {Code: 0x1A, State: 1}}},
		{name: "uppercase Hungarian accented letter", char: 'Ő', want: []interceptionKeyboardStroke{{Code: 0x2A, State: 0}, {Code: 0x1A, State: 0}, {Code: 0x1A, State: 1}, {Code: 0x2A, State: 1}}},
		{name: "exclamation uses Shift plus physical 4", char: '!', want: []interceptionKeyboardStroke{{Code: 0x2A, State: 0}, {Code: 0x05, State: 0}, {Code: 0x05, State: 1}, {Code: 0x2A, State: 1}}},
		{name: "AltGr at sign uses E0 state", char: '@', want: []interceptionKeyboardStroke{{Code: 0x38, State: 2}, {Code: 0x2F, State: 0}, {Code: 0x2F, State: 1}, {Code: 0x38, State: 3}}},
		{name: "AltGr euro uses E0 state", char: '€', want: []interceptionKeyboardStroke{{Code: 0x38, State: 2}, {Code: 0x16, State: 0}, {Code: 0x16, State: 1}, {Code: 0x38, State: 3}}},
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

func TestInterceptionTextUsesOneOrderedBatch(t *testing.T) {
	sender := &recordingInterceptionStrokeSender{}
	if err := sendInterceptionText(sender, "aA!@"); err != nil { t.Fatal(err) }
	if sender.calls != 1 || len(sender.batches) != 1 { t.Fatalf("native send calls = %d, want 1", sender.calls) }
	want, err := interceptionStrokesForText("aA!@")
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(sender.batches[0], want) { t.Fatalf("batch = %#v, want %#v", sender.batches[0], want) }
	if len(sender.batches[0]) != 14 { t.Fatalf("batch has %d strokes, want 14", len(sender.batches[0])) }
}

func TestInterceptionUnsupportedRune(t *testing.T) {
	if _, err := interceptionStrokesForRune('😀'); err == nil { t.Fatal("expected unmapped rune to return an error") }
	if _, err := interceptionStrokesForKey("not-a-key"); err == nil { t.Fatal("expected unsupported key to return an error") }
}
