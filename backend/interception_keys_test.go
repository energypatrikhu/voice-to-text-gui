package main

import (
	"reflect"
	"testing"
)

func TestInterceptionHungarianCharacterMappings(t *testing.T) {
	tests := []struct {
		char rune
		want []uint16
	}{
		{char: 'á', want: []uint16{0x28}},
		{char: 'é', want: []uint16{0x27}},
		{char: 'í', want: []uint16{0x56}},
		{char: 'ó', want: []uint16{0x0D}},
		{char: 'ö', want: []uint16{0x0B}},
		{char: 'ő', want: []uint16{0x1A}},
		{char: 'ú', want: []uint16{0x1B}},
		{char: 'ü', want: []uint16{0x0C}},
		{char: 'ű', want: []uint16{0x2B}},
		{char: 'Á', want: []uint16{0x2A, 0x28}},
		{char: 'Ő', want: []uint16{0x2A, 0x1A}},
		{char: '!', want: []uint16{0x2A, 0x05}},
		{char: '@', want: []uint16{0xE038, 0x2F}},
		{char: '€', want: []uint16{0xE038, 0x16}},
		{char: '\n', want: []uint16{0x1C}},
	}
	for _, test := range tests {
		got, err := interceptionStrokesForRune(test.char)
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", test.char, err)
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("%q: got %#v, want %#v", test.char, got, test.want)
		}
	}
}

func TestInterceptionNamedKeys(t *testing.T) {
	tests := []struct {
		key  string
		want []uint16
	}{
		{key: "f8", want: []uint16{0x42}},
		{key: "enter", want: []uint16{0x1C}},
		{key: "pageup", want: []uint16{0x49}},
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

func TestInterceptionRejectsUnmappedRune(t *testing.T) {
	if _, err := interceptionStrokesForRune('🙂'); err == nil {
		t.Fatal("expected unmapped rune to return an error")
	}
}
