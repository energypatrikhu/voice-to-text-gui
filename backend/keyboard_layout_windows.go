//go:build windows

package main

import "fmt"

const mapVKToVSCEx = 4

var (
	procVkKeyScanExW    = user32.NewProc("VkKeyScanExW")
	procMapVirtualKeyEx = user32.NewProc("MapVirtualKeyExW")
)

// windowsInterceptionKeyMapper resolves text against the active target window's
// keyboard layout. This avoids assuming that every machine uses the Hungarian
// physical layout just because the speech recognizer is Hungarian.
type windowsInterceptionKeyMapper struct {
	layout uintptr
}

func newWindowsInterceptionKeyMapper() (*windowsInterceptionKeyMapper, error) {
	var layout uintptr

	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd != 0 {
		threadID, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
		if threadID != 0 {
			layout, _, _ = procGetKeyboardLayout.Call(threadID)
		}
	}
	if layout == 0 {
		layout, _, _ = procGetKeyboardLayout.Call(0)
	}
	if layout == 0 {
		return nil, fmt.Errorf("could not determine the active Windows keyboard layout")
	}
	return &windowsInterceptionKeyMapper{layout: layout}, nil
}

func (m *windowsInterceptionKeyMapper) MapCharacter(character rune) (interceptionKeyMapping, []interceptionKeyMapping, error) {
	if m == nil || m.layout == 0 {
		return interceptionKeyMapping{}, nil, fmt.Errorf("Windows keyboard layout is not initialized")
	}
	if character < 0 || character > 0xFFFF || (character >= 0xD800 && character <= 0xDFFF) {
		return interceptionKeyMapping{}, nil, fmt.Errorf("character U+%04X cannot be represented by a Windows physical key", character)
	}

	result, _, _ := procVkKeyScanExW.Call(uintptr(uint16(character)), m.layout)
	encoded := uint16(result)
	if int16(encoded) == -1 {
		return interceptionKeyMapping{}, nil, fmt.Errorf("character %q is not available on the active keyboard layout", character)
	}

	virtualKey := encoded & 0x00FF
	shiftState := uint8(encoded >> 8)
	modifierVirtualKeys, err := interceptionModifierVirtualKeys(shiftState)
	if err != nil {
		return interceptionKeyMapping{}, nil, fmt.Errorf("map character %q: %w", character, err)
	}

	key, err := m.MapVirtualKey(virtualKey)
	if err != nil {
		return interceptionKeyMapping{}, nil, fmt.Errorf("map character %q: %w", character, err)
	}
	modifiers := make([]interceptionKeyMapping, 0, len(modifierVirtualKeys))
	for _, modifierVK := range modifierVirtualKeys {
		mapping, err := m.MapVirtualKey(modifierVK)
		if err != nil {
			return interceptionKeyMapping{}, nil, fmt.Errorf("map modifier for %q: %w", character, err)
		}
		modifiers = append(modifiers, mapping)
	}
	return key, modifiers, nil
}

func (m *windowsInterceptionKeyMapper) MapVirtualKey(virtualKey uint16) (interceptionKeyMapping, error) {
	if m == nil || m.layout == 0 {
		return interceptionKeyMapping{}, fmt.Errorf("Windows keyboard layout is not initialized")
	}
	result, _, _ := procMapVirtualKeyEx.Call(uintptr(virtualKey), mapVKToVSCEx, m.layout)
	mapping, err := interceptionMappingFromScanCode(uint32(result))
	if err != nil {
		return interceptionKeyMapping{}, fmt.Errorf("virtual key 0x%02X: %w", virtualKey, err)
	}
	return mapping, nil
}
