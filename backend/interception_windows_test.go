//go:build windows

package main

import (
	"testing"

	"github.com/rpdg/winput"
)

func TestInterceptionNamedKeysUseWinputKeyDefinitions(t *testing.T) {
	tests := map[string]winput.Key{
		"enter": winput.KeyEnter,
		"comma": winput.KeyComma,
		"minus": winput.KeyMinus,
		"period": winput.KeyDot,
		"left": winput.KeyLeft,
		"f8": winput.KeyF8,
		"f13": interceptionKeyF13,
		"f24": interceptionKeyF24,
		"printscreen": interceptionKeyPrintScreen,
		"numpad4": winput.KeyNumpad4,
		"numpadenter": winput.KeyNumpadEnter,
	}
	for name, want := range tests {
		got, ok := interceptionKeyForName(name)
		if !ok || got != want {
			t.Errorf("interceptionKeyForName(%q) = %#x, %t; want %#x", name, got, ok, want)
		}
	}
}

func TestInterceptionNamedKeyLookupNormalizesCaseAndWhitespace(t *testing.T) {
	got, ok := interceptionKeyForName("  F13  ")
	if !ok || got != interceptionKeyF13 {
		t.Fatalf("got %#x, %t; want F13", got, ok)
	}
}
