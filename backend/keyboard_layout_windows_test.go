//go:build windows

package main

import (
	"testing"
	"unsafe"

	"github.com/rpdg/winput"
	"golang.org/x/sys/windows"
)

func hasKeyboardModifier(modifiers []winput.Key, want winput.Key) bool {
	for _, modifier := range modifiers {
		if modifier == want {
			return true
		}
	}
	return false
}

func TestMapKeyboardRuneUsesScanCodeAndShift(t *testing.T) {
	got, err := mapKeyboardRune('ű', 0x015B, 0x001A, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.key != winput.KeyLBr {
		t.Fatalf("key = %#04x; want %#04x", got.key, winput.KeyLBr)
	}
	if !hasKeyboardModifier(got.modifiers, winput.KeyLeftShift) {
		t.Fatalf("modifiers = %#v; want Shift", got.modifiers)
	}
}

func TestMapKeyboardRuneMapsAltGrToRightAlt(t *testing.T) {
	got, err := mapKeyboardRune('@', 0x0656, 0x002F, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.key != winput.KeyV {
		t.Fatalf("key = %#04x; want %#04x", got.key, winput.KeyV)
	}
	if !hasKeyboardModifier(got.modifiers, winput.KeyLeftCtrl) ||
		!hasKeyboardModifier(got.modifiers, winput.KeyRightAlt) {
		t.Fatalf("modifiers = %#v; want left Ctrl + right Alt (AltGr)", got.modifiers)
	}
}

func TestMapKeyboardRuneAccountsForCapsLock(t *testing.T) {
	lowerWithCaps, err := mapKeyboardRune('a', 0x0041, 0x001E, true)
	if err != nil {
		t.Fatal(err)
	}
	if !hasKeyboardModifier(lowerWithCaps.modifiers, winput.KeyLeftShift) {
		t.Fatalf("lowercase with Caps Lock should require Shift, got %#v", lowerWithCaps.modifiers)
	}

	upperWithCaps, err := mapKeyboardRune('A', 0x0141, 0x001E, true)
	if err != nil {
		t.Fatal(err)
	}
	if hasKeyboardModifier(upperWithCaps.modifiers, winput.KeyLeftShift) {
		t.Fatalf("uppercase with Caps Lock should not require Shift, got %#v", upperWithCaps.modifiers)
	}
}

func TestMapKeyboardRuneRejectsUnsupportedMappings(t *testing.T) {
	tests := []struct {
		name      string
		r         rune
		packed    uint16
		scan      uint16
		wantError bool
	}{
		{name: "unmapped", r: '€', packed: 0xFFFF, wantError: true},
		{name: "missing scan code", r: 'a', packed: 0x0041, scan: 0, wantError: true},
		{name: "invalid E1 scan code", r: 'a', packed: 0x0041, scan: 0xE145, wantError: true},
		{name: "supplementary character", r: '😀', packed: 0x0041, scan: 0x001E, wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := mapKeyboardRune(test.r, test.packed, test.scan, false)
			if (err != nil) != test.wantError {
				t.Fatalf("error = %v; wantError %t", err, test.wantError)
			}
		})
	}
}

func TestHungarianQWERTZLayout(t *testing.T) {
	name, err := windows.UTF16PtrFromString("0000040E")
	if err != nil {
		t.Fatal(err)
	}
	load := user32.NewProc("LoadKeyboardLayoutW")
	unload := user32.NewProc("UnloadKeyboardLayout")
	const klfNotellShell = 0x00000080
	hkl, _, _ := load.Call(uintptr(unsafe.Pointer(name)), klfNotellShell)
	if hkl == 0 {
		t.Skip("Hungarian keyboard layout is not installed on this Windows runner")
	}
	defer unload.Call(hkl)

	z, err := keyboardRuneForLayout('z', hkl, false)
	if err != nil {
		t.Fatalf("map Hungarian z: %v", err)
	}
	y, err := keyboardRuneForLayout('y', hkl, false)
	if err != nil {
		t.Fatalf("map Hungarian y: %v", err)
	}
	if z.key != winput.KeyY || y.key != winput.KeyZ {
		t.Fatalf("Hungarian QWERTZ positions: z=%#04x y=%#04x; want z=%#04x y=%#04x",
			z.key, y.key, winput.KeyY, winput.KeyZ)
	}

	for _, r := range []rune("áéíóöőúüűÁÉÍÓÖŐÚÜŰ") {
		if _, err := keyboardRuneForLayout(r, hkl, false); err != nil {
			t.Errorf("Hungarian character %q was not mapped: %v", r, err)
		}
	}

	lower, err := keyboardRuneForLayout('á', hkl, false)
	if err != nil {
		t.Fatal(err)
	}
	upper, err := keyboardRuneForLayout('Á', hkl, false)
	if err != nil {
		t.Fatal(err)
	}
	if lower.key != upper.key ||
		!hasKeyboardModifier(upper.modifiers, winput.KeyLeftShift) ||
		hasKeyboardModifier(lower.modifiers, winput.KeyLeftShift) {
		t.Fatalf("Hungarian á/Á mapping does not use the same key with Shift: lower=%#v upper=%#v", lower, upper)
	}
}
