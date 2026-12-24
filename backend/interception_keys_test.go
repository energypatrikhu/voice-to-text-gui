package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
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

type testInterceptionKeyboardMapper struct{}

func (testInterceptionKeyboardMapper) MapCharacter(character rune) (interceptionKeyMapping, []interceptionKeyMapping, error) {
	switch character {
	case 'a':
		return interceptionKeyMapping{code: 0x1E}, nil, nil
	case 'A':
		return interceptionKeyMapping{code: 0x1E}, []interceptionKeyMapping{{code: 0x2A}}, nil
	case '!':
		return interceptionKeyMapping{code: 0x05}, []interceptionKeyMapping{{code: 0x2A}}, nil
	case '@':
		return interceptionKeyMapping{code: 0x2F}, []interceptionKeyMapping{{code: 0x38, flags: interceptionKeyE0}}, nil
	case 'ő':
		return interceptionKeyMapping{code: 0x1A}, nil, nil
	default:
		return interceptionKeyMapping{}, nil, fmt.Errorf("test layout has no mapping for %q", character)
	}
}

func (testInterceptionKeyboardMapper) MapVirtualKey(vk uint16) (interceptionKeyMapping, error) {
	mappings := map[uint16]interceptionKeyMapping{
		0x08: {code: 0x0E},                         // Backspace
		0x09: {code: 0x0F},                         // Tab
		0x0D: {code: 0x1C},                         // Enter
		0xA0: {code: 0x2A},                         // left Shift
		0xA1: {code: 0x36},                         // right Shift
		0xA2: {code: 0x1D},                         // left Ctrl
		0xA3: {code: 0x1D, flags: interceptionKeyE0}, // right Ctrl
		0xA4: {code: 0x38},                         // left Alt
		0xA5: {code: 0x38, flags: interceptionKeyE0}, // right Alt / AltGr
		0x21: {code: 0x49, flags: interceptionKeyE0}, // Page Up
		0x25: {code: 0x4B, flags: interceptionKeyE0}, // Left arrow
		0x6F: {code: 0x35, flags: interceptionKeyE0}, // Numpad divide
		0x70: {code: 0x3B},                         // F1
		0x87: {code: 0x76},                         // F24
	}
	mapping, ok := mappings[vk]
	if !ok {
		return interceptionKeyMapping{}, fmt.Errorf("test layout has no VK 0x%02X", vk)
	}
	return mapping, nil
}

func TestInterceptionKeyboardStrokeMatchesNativeABI(t *testing.T) {
	if got := unsafe.Sizeof(interceptionKeyboardStroke{}); got != 8 {
		t.Fatalf("InterceptionKeyStroke size = %d, want 8 bytes", got)
	}
}

func TestInterceptionMappingFromWindowsExtendedScanCodes(t *testing.T) {
	tests := []struct {
		name      string
		scanCode  uint32
		want      interceptionKeyMapping
		wantError bool
	}{
		{name: "ordinary", scanCode: 0x001D, want: interceptionKeyMapping{code: 0x1D}},
		{name: "E0 right control", scanCode: 0xE01D, want: interceptionKeyMapping{code: 0x1D, flags: interceptionKeyE0}},
		{name: "E0 right alt", scanCode: 0xE038, want: interceptionKeyMapping{code: 0x38, flags: interceptionKeyE0}},
		{name: "E1 sequence", scanCode: 0xE11D, want: interceptionKeyMapping{code: 0x1D, flags: interceptionKeyE1}},
		{name: "no scan code", scanCode: 0, wantError: true},
		{name: "unknown prefix", scanCode: 0xAA1D, wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := interceptionMappingFromScanCode(test.scanCode)
			if test.wantError {
				if err == nil {
					t.Fatalf("mapping 0x%X unexpectedly succeeded: %#v", test.scanCode, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("mapping 0x%X failed: %v", test.scanCode, err)
			}
			if got != test.want {
				t.Fatalf("mapping 0x%X = %#v, want %#v", test.scanCode, got, test.want)
			}
		})
	}
}

func TestInterceptionAltGrUsesRightAltWithoutDuplicateControl(t *testing.T) {
	tests := []struct {
		state uint8
		want  []uint16
	}{
		{state: 0, want: nil},
		{state: 1, want: []uint16{0xA0}},
		{state: 2, want: []uint16{0xA2}},
		{state: 4, want: []uint16{0xA4}},
		{state: 6, want: []uint16{0xA5}},
		{state: 7, want: []uint16{0xA0, 0xA5}},
	}
	for _, test := range tests {
		got, err := interceptionModifierVirtualKeys(test.state)
		if err != nil {
			t.Fatalf("state %d: %v", test.state, err)
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("state %d modifiers = %#v, want %#v", test.state, got, test.want)
		}
	}
	if _, err := interceptionModifierVirtualKeys(0x08); err == nil {
		t.Fatal("reserved modifier state unexpectedly succeeded")
	}
}

func TestInterceptionRuneMappingUsesBalancedModifierOrder(t *testing.T) {
	mapper := testInterceptionKeyboardMapper{}
	tests := []struct {
		name string
		char rune
		want []interceptionKeyboardStroke
	}{
		{
			name: "plain letter",
			char: 'a',
			want: []interceptionKeyboardStroke{
				{Code: 0x1E, State: interceptionKeyDown},
				{Code: 0x1E, State: interceptionKeyUp},
			},
		},
		{
			name: "uppercase letter",
			char: 'A',
			want: []interceptionKeyboardStroke{
				{Code: 0x2A, State: interceptionKeyDown},
				{Code: 0x1E, State: interceptionKeyDown},
				{Code: 0x1E, State: interceptionKeyUp},
				{Code: 0x2A, State: interceptionKeyUp},
			},
		},
		{
			name: "Hungarian accented letter",
			char: 'ő',
			want: []interceptionKeyboardStroke{
				{Code: 0x1A, State: interceptionKeyDown},
				{Code: 0x1A, State: interceptionKeyUp},
			},
		},
		{
			name: "exclamation",
			char: '!',
			want: []interceptionKeyboardStroke{
				{Code: 0x2A, State: interceptionKeyDown},
				{Code: 0x05, State: interceptionKeyDown},
				{Code: 0x05, State: interceptionKeyUp},
				{Code: 0x2A, State: interceptionKeyUp},
			},
		},
		{
			name: "AltGr at sign",
			char: '@',
			want: []interceptionKeyboardStroke{
				{Code: 0x38, State: interceptionKeyE0},
				{Code: 0x2F, State: interceptionKeyDown},
				{Code: 0x2F, State: interceptionKeyUp},
				{Code: 0x38, State: interceptionKeyE0 | interceptionKeyUp},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := interceptionStrokesForRune(test.char, mapper)
			if err != nil {
				t.Fatalf("mapping failed: %v", err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("got %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestInterceptionNamedKeysUseLayoutMappedExtendedFlags(t *testing.T) {
	mapper := testInterceptionKeyboardMapper{}
	tests := []struct {
		key  string
		want []interceptionKeyboardStroke
	}{
		{key: "pageup", want: []interceptionKeyboardStroke{{Code: 0x49, State: interceptionKeyE0}, {Code: 0x49, State: interceptionKeyE0 | interceptionKeyUp}}},
		{key: "arrowleft", want: []interceptionKeyboardStroke{{Code: 0x4B, State: interceptionKeyE0}, {Code: 0x4B, State: interceptionKeyE0 | interceptionKeyUp}}},
		{key: "numpaddivide", want: []interceptionKeyboardStroke{{Code: 0x35, State: interceptionKeyE0}, {Code: 0x35, State: interceptionKeyE0 | interceptionKeyUp}}},
		{key: "rctrl", want: []interceptionKeyboardStroke{{Code: 0x1D, State: interceptionKeyE0}, {Code: 0x1D, State: interceptionKeyE0 | interceptionKeyUp}}},
		{key: "altgr", want: []interceptionKeyboardStroke{{Code: 0x38, State: interceptionKeyE0}, {Code: 0x38, State: interceptionKeyE0 | interceptionKeyUp}}},
		{key: "f1", want: []interceptionKeyboardStroke{{Code: 0x3B, State: interceptionKeyDown}, {Code: 0x3B, State: interceptionKeyUp}}},
		{key: "f24", want: []interceptionKeyboardStroke{{Code: 0x76, State: interceptionKeyDown}, {Code: 0x76, State: interceptionKeyUp}}},
	}
	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			got, err := interceptionStrokesForKey(test.key, mapper)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("got %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestInterceptionPartialBatchReleasesOnlyOutstandingKeys(t *testing.T) {
	strokes, err := interceptionStrokesForRune('A', testInterceptionKeyboardMapper{})
	if err != nil {
		t.Fatal(err)
	}

	got := interceptionKeyUpsForSentPrefix(strokes, 2)
	want := []interceptionKeyboardStroke{
		{Code: 0x1E, State: interceptionKeyUp, Information: interceptionSyntheticInputTag},
		{Code: 0x2A, State: interceptionKeyUp, Information: interceptionSyntheticInputTag},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("partial batch releases = %#v, want %#v", got, want)
	}

	// Once the letter-up has been written, only Shift remains pressed.
	got = interceptionKeyUpsForSentPrefix(strokes, 3)
	want = []interceptionKeyboardStroke{
		{Code: 0x2A, State: interceptionKeyUp, Information: interceptionSyntheticInputTag},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("modifier cleanup = %#v, want %#v", got, want)
	}
	if got = interceptionKeyUpsForSentPrefix(strokes, 0); len(got) != 0 {
		t.Fatalf("zero written strokes should need no cleanup: %#v", got)
	}
}

func TestInterceptionTextIsBatchedIntoOneNativeCall(t *testing.T) {
	sender := &recordingInterceptionStrokeSender{}
	if err := sendInterceptionText(sender, "aA!@", 0, testInterceptionKeyboardMapper{}); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 1 || len(sender.batches) != 1 {
		t.Fatalf("native send calls = %d, want one batched call", sender.calls)
	}

	want, err := interceptionStrokesForText("aA!@", testInterceptionKeyboardMapper{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sender.batches[0], want) {
		t.Fatalf("sent batch = %#v, want %#v", sender.batches[0], want)
	}
	if len(sender.batches[0]) != 14 {
		t.Fatalf("batch has %d strokes, want 14", len(sender.batches[0]))
	}
}

func TestInterceptionTextSplitsLargeBatchesAtCharacterBoundaries(t *testing.T) {
	sender := &recordingInterceptionStrokeSender{}
	text := strings.Repeat("a", interceptionTextBatchRunes+1)
	if err := sendInterceptionText(sender, text, 0, testInterceptionKeyboardMapper{}); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 2 || len(sender.batches) != 2 {
		t.Fatalf("native send calls = %d, want two bounded batches", sender.calls)
	}
	if len(sender.batches[0]) != interceptionTextBatchRunes*2 || len(sender.batches[1]) != 2 {
		t.Fatalf("batch sizes = %d and %d, want %d and 2",
			len(sender.batches[0]), len(sender.batches[1]), interceptionTextBatchRunes*2)
	}
}

func TestInterceptionAnimatedTextUsesOneCompleteCallPerCharacter(t *testing.T) {
	sender := &recordingInterceptionStrokeSender{}
	if err := sendInterceptionText(sender, "aa", time.Millisecond, testInterceptionKeyboardMapper{}); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 2 || len(sender.batches) != 2 {
		t.Fatalf("native send calls = %d, want two complete character calls", sender.calls)
	}
	for index, batch := range sender.batches {
		if len(batch) != 2 || batch[0].State&interceptionKeyUp != 0 || batch[1].State&interceptionKeyUp == 0 {
			t.Errorf("character batch %d = %#v, expected a balanced down/up pair", index, batch)
		}
	}
}

func TestInterceptionTextPreflightsTheWholeString(t *testing.T) {
	sender := &recordingInterceptionStrokeSender{}
	err := sendInterceptionText(sender, "a😀", 0, testInterceptionKeyboardMapper{})
	if err == nil {
		t.Fatal("expected unmapped character error")
	}
	if sender.calls != 0 {
		t.Fatalf("sent %d partial batch(es) before discovering unsupported character", sender.calls)
	}
}

func TestInterceptionVirtualKeyNames(t *testing.T) {
	tests := []struct {
		name string
		want uint16
		ok   bool
	}{
		{name: "f24", want: 0x87, ok: true},
		{name: "numpad7", want: 0x67, ok: true},
		{name: "rctrl", want: 0xA3, ok: true},
		{name: "altgr", want: 0xA5, ok: true},
		{name: "pageup", want: 0x21, ok: true},
		{name: "unknown", ok: false},
	}
	for _, test := range tests {
		got, ok := interceptionVirtualKeyForName(test.name)
		if got != test.want || ok != test.ok {
			t.Errorf("%s: got (0x%02X, %t), want (0x%02X, %t)", test.name, got, ok, test.want, test.ok)
		}
	}
}

func TestInterceptionPartialRepeatedKeyBatchReleasesOnlyTheLastPress(t *testing.T) {
	strokes, err := interceptionStrokesForText("aa", testInterceptionKeyboardMapper{})
	if err != nil {
		t.Fatal(err)
	}
	// The first "a" is fully written; only the second key-down reached the driver.
	got := interceptionKeyUpsForSentPrefix(strokes, 3)
	want := []interceptionKeyboardStroke{
		{Code: 0x1E, State: interceptionKeyUp, Information: interceptionSyntheticInputTag},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repeated-key cleanup = %#v, want exactly one release %#v", got, want)
	}
}

func TestInterceptionTextNormalizesLineEndingsAndMapsControls(t *testing.T) {
	mapper := testInterceptionKeyboardMapper{}
	strokes, err := interceptionStrokesForText("\r\n\t\b", mapper)
	if err != nil {
		t.Fatal(err)
	}
	want := []interceptionKeyboardStroke{
		{Code: 0x1C, State: interceptionKeyDown},
		{Code: 0x1C, State: interceptionKeyUp},
		{Code: 0x0F, State: interceptionKeyDown},
		{Code: 0x0F, State: interceptionKeyUp},
		{Code: 0x0E, State: interceptionKeyDown},
		{Code: 0x0E, State: interceptionKeyUp},
	}
	if !reflect.DeepEqual(strokes, want) {
		t.Fatalf("control character strokes = %#v, want %#v", strokes, want)
	}
}
