package main

import (
	"reflect"
	"testing"
)

func TestInterceptionLegacyNodeHardwareRuneMappings(t *testing.T) {
	tests := []struct {
		name string
		char rune
		want []uint16
	}{
		{name: "plain letter", char: 'a', want: []uint16{0x1E}},
		{name: "uppercase letter", char: 'A', want: []uint16{0x2A, 0x1E}},
		{name: "Hungarian accented letter", char: 'ő', want: []uint16{0x1A}},
		{name: "uppercase Hungarian accented letter", char: 'Ő', want: []uint16{0x2A, 0x1A}},
		{name: "exclamation uses Shift plus physical 4 key", char: '!', want: []uint16{0x2A, 0x05}},
		{name: "question mark", char: '?', want: []uint16{0x2A, 0x33}},
		{name: "AltGr at sign", char: '@', want: []uint16{0xE038, 0x2F}},
		{name: "AltGr euro", char: '€', want: []uint16{0xE038, 0x16}},
		{name: "space", char: ' ', want: []uint16{0x39}},
		{name: "tab", char: '\t', want: []uint16{0x0F}},
	}
	for _, test := range tests {
		got, err := interceptionStrokesForRune(test.char)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", test.name, err)
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: got %#v, want %#v", test.name, got, test.want)
		}
	}
}

func TestInterceptionUnsupportedLegacyRune(t *testing.T) {
	if _, err := interceptionStrokesForRune('😀'); err == nil {
		t.Fatal("expected unmapped rune to return an error")
	}
}

func TestInterceptionNamedKeys(t *testing.T) {
	tests := []struct {
		key  string
		want []uint16
	}{
		{key: "f8", want: []uint16{0x42}},
		{key: "enter", want: []uint16{0x1C}},
		{key: "pageup", want: []uint16{0xE049}},
		{key: "pagedown", want: []uint16{0xE051}},
		{key: "arrowleft", want: []uint16{0xE04B}},
		{key: "numpaddivide", want: []uint16{0xE035}},
	}
	for _, test := range tests {
		got, err := interceptionStrokesForKey(test.key)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", test.key, err)
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: got %#v, want %#v", test.key, got, test.want)
		}
	}
}
