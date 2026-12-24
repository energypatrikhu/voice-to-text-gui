package main

import (
	"reflect"
	"testing"
)

func TestInterceptionForegroundLayoutMappings(t *testing.T) {
	tests := []struct {
		name      string
		scanCode  uint32
		modifiers uint16
		want      []uint16
	}{
		{name: "plain letter", scanCode: 0x001E, want: []uint16{0x1E}},
		{name: "uppercase letter", scanCode: 0x001E, modifiers: 1, want: []uint16{0x2A, 0x1E}},
		{name: "AltGr character", scanCode: 0x0016, modifiers: 6, want: []uint16{0x1D, 0xE038, 0x16}},
		{name: "shifted AltGr character", scanCode: 0x0016, modifiers: 7, want: []uint16{0x1D, 0xE038, 0x2A, 0x16}},
		{name: "extended key", scanCode: 0xE04B, want: []uint16{0xE04B}},
	}
	for _, test := range tests {
		got, err := interceptionStrokesForLayout(test.scanCode, test.modifiers)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", test.name, err)
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: got %#v, want %#v", test.name, got, test.want)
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

func TestInterceptionRejectsInvalidLayoutScanCode(t *testing.T) {
	if _, err := interceptionStrokesForLayout(0, 0); err == nil {
		t.Fatal("expected an empty scan code to return an error")
	}
	if _, err := interceptionStrokesForLayout(0x0102, 0); err == nil {
		t.Fatal("expected an unsupported scan-code prefix to return an error")
	}
	if _, err := interceptionStrokesForLayout(0x001E, 0x08); err == nil {
		t.Fatal("expected an unsupported modifier state to return an error")
	}
}
