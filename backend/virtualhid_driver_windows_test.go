//go:build windows

package main

import "testing"

func TestVirtualHIDSupportsHungarianKeyMap(t *testing.T) {
	for _, character := range []rune("Seven days! Halló! árvíztűrő tükörfúrógép @ €") {
		strokes, err := interceptionStrokesForRune(character)
		if err != nil {
			t.Fatalf("interception mapping for %q: %v", character, err)
		}
		for _, scanCode := range strokes {
			if !virtualHIDSupportsScanCode(scanCode) {
				t.Errorf("Virtual HID does not support scan code 0x%04X for %q", scanCode, character)
			}
		}
	}
}

func TestVirtualHIDRejectsUnsupportedScanCodes(t *testing.T) {
	for _, scanCode := range []uint16{0, 0xE039, 0xE060, 0xFFFF} {
		if virtualHIDSupportsScanCode(scanCode) {
			t.Errorf("unexpected HID scan-code support for 0x%04X", scanCode)
		}
	}
}
