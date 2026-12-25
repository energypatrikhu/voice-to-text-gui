//go:build windows

package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/rpdg/winput"
)

const (
	mapVirtualKeyVKToVSCEx = 4
	vkCapsLock             = 0x14
	keyboardShiftFlag      = 0x01
	keyboardCtrlFlag       = 0x02
	keyboardAltFlag        = 0x04
	winputCharacterHold    = 30 * time.Millisecond
	winputModifierLead     = 10 * time.Millisecond
)

var (
	procVkKeyScanExW    = user32.NewProc("VkKeyScanExW")
	procMapVirtualKeyEx = user32.NewProc("MapVirtualKeyExW")
	procGetKeyState     = user32.NewProc("GetKeyState")
)

// keyboardRuneMapping is the physical key and modifier chord that produces
// one rune under a particular Windows keyboard layout.
type keyboardRuneMapping struct {
	key       winput.Key
	modifiers []winput.Key
}

// mapKeyboardRune converts the result of VkKeyScanExW and MapVirtualKeyExW
// into the Set 1 scan-code representation used by winput.
func mapKeyboardRune(r rune, vkAndModifiers, scanCode uint16, capsLock bool) (keyboardRuneMapping, error) {
	if r > 0xFFFF {
		return keyboardRuneMapping{}, fmt.Errorf("character %q (U+%X) is outside the Windows keyboard-layout mapping range", r, r)
	}
	if vkAndModifiers == 0xFFFF || scanCode == 0 {
		return keyboardRuneMapping{}, fmt.Errorf("character %q (U+%04X) is not available on the foreground keyboard layout", r, r)
	}

	modifierFlags := byte(vkAndModifiers >> 8)
	if modifierFlags & ^byte(keyboardShiftFlag|keyboardCtrlFlag|keyboardAltFlag) != 0 {
		return keyboardRuneMapping{}, fmt.Errorf("character %q requires unsupported keyboard-layout modifiers 0x%02X", r, modifierFlags)
	}

	key := winput.Key(scanCode)
	if _, _, ok := key.Decode(); !ok {
		return keyboardRuneMapping{}, fmt.Errorf("character %q maps to unsupported scan code 0x%04X", r, scanCode)
	}

	ctrl := modifierFlags&keyboardCtrlFlag != 0
	alt := modifierFlags&keyboardAltFlag != 0
	shift := modifierFlags&keyboardShiftFlag != 0

	// VkKeyScanEx reports the character's normal Shift state. Caps Lock
	// reverses that state for letters, just as it does for physical typing.
	if unicode.IsLetter(r) && capsLock {
		shift = !shift
	}

	mapping := keyboardRuneMapping{key: key}
	switch {
	case ctrl && alt:
		// Windows represents AltGr as the Ctrl+Alt shift state. On a
		// physical keyboard this is left Ctrl plus right Alt.
		mapping.modifiers = append(mapping.modifiers, winput.KeyLeftCtrl, winput.KeyRightAlt)
	case ctrl:
		mapping.modifiers = append(mapping.modifiers, winput.KeyLeftCtrl)
	case alt:
		mapping.modifiers = append(mapping.modifiers, winput.KeyLeftAlt)
	}
	if shift {
		mapping.modifiers = append(mapping.modifiers, winput.KeyLeftShift)
	}
	return mapping, nil
}

// foregroundKeyboardLayout returns the HKL belonging to the foreground
// window's UI thread, rather than assuming the current thread's layout.
func foregroundKeyboardLayout() (uintptr, error) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return 0, fmt.Errorf("there is no foreground window to resolve its keyboard layout")
	}
	threadID, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
	if threadID == 0 {
		return 0, fmt.Errorf("could not resolve the foreground window's UI thread")
	}
	layout, _, _ := procGetKeyboardLayout.Call(threadID)
	if layout == 0 {
		return 0, fmt.Errorf("could not resolve the foreground window's keyboard layout")
	}
	return layout, nil
}

func keyboardRuneForLayout(r rune, layout uintptr, capsLock bool) (keyboardRuneMapping, error) {
	switch r {
	case '\n', '\r':
		return keyboardRuneMapping{key: winput.KeyEnter}, nil
	case '\t':
		return keyboardRuneMapping{key: winput.KeyTab}, nil
	}
	if layout == 0 {
		return keyboardRuneMapping{}, fmt.Errorf("foreground keyboard layout is unavailable")
	}
	if r > 0xFFFF {
		return keyboardRuneMapping{}, fmt.Errorf("character %q (U+%X) is outside the Windows keyboard-layout mapping range", r, r)
	}

	packed, _, _ := procVkKeyScanExW.Call(uintptr(uint16(r)), layout)
	vkAndModifiers := uint16(packed & 0xFFFF)
	if vkAndModifiers == 0xFFFF {
		return keyboardRuneMapping{}, fmt.Errorf("character %q (U+%04X) is not available on the foreground keyboard layout", r, r)
	}
	vk := uint16(byte(vkAndModifiers))
	scan, _, _ := procMapVirtualKeyEx.Call(uintptr(vk), mapVirtualKeyVKToVSCEx, layout)
	return mapKeyboardRune(r, vkAndModifiers, uint16(scan), capsLock)
}

func foregroundCapsLockEnabled() bool {
	state, _, _ := procGetKeyState.Call(vkCapsLock)
	return uint16(state)&1 != 0
}

// pressMappedRune sends the modifier chord and character as physical HID
// key-down/key-up events. All successfully pressed keys are released even if
// a later operation fails.
func pressMappedRune(target *winput.WindowInput, mapping keyboardRuneMapping) (result error) {
	pressed := make([]winput.Key, 0, len(mapping.modifiers)+1)
	defer func() {
		for i := len(pressed) - 1; i >= 0; i-- {
			result = errors.Join(result, target.KeyUp(pressed[i]))
		}
	}()

	for _, modifier := range mapping.modifiers {
		if err := target.KeyDown(modifier); err != nil {
			return err
		}
		pressed = append(pressed, modifier)
		time.Sleep(winputModifierLead)
	}

	if err := target.KeyDown(mapping.key); err != nil {
		return err
	}
	pressed = append(pressed, mapping.key)
	time.Sleep(winputCharacterHold)
	return nil
}

// typeInterceptionText resolves every rune before sending any input, then
// types using the foreground window's active layout. This intentionally
// bypasses winput.Type's US-QWERTY-only rune table while keeping winput's
// HID key transport and foreground checks.
func typeInterceptionText(target *winput.WindowInput, text string, characterGap time.Duration) error {
	if text == "" {
		return nil
	}
	if target == nil {
		return fmt.Errorf("Interception target is unavailable")
	}
	if characterGap < 0 {
		return fmt.Errorf("typing interval cannot be negative")
	}

	// Treat Windows and Unix line endings consistently.
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	layout, err := foregroundKeyboardLayout()
	if err != nil {
		return err
	}
	capsLock := foregroundCapsLockEnabled()

	runes := []rune(text)
	mappings := make([]keyboardRuneMapping, len(runes))
	for i, r := range runes {
		mappings[i], err = keyboardRuneForLayout(r, layout, capsLock)
		if err != nil {
			return err
		}
	}

	for i, mapping := range mappings {
		if err := pressMappedRune(target, mapping); err != nil {
			return err
		}
		if characterGap > 0 && i < len(mappings)-1 {
			time.Sleep(characterGap)
		}
	}
	return nil
}
