package main

import (
	"fmt"
	"strings"
	"time"
)

const interceptionSyntheticInputTag uint32 = 0x56545447

func isApplicationSyntheticInput(extra uintptr) bool {
	return uint32(extra) == interceptionSyntheticInputTag
}

const (
	interceptionKeyDown = uint16(0x00)
	interceptionKeyUp   = uint16(0x01)
	interceptionKeyE0   = uint16(0x02)
	interceptionKeyE1   = uint16(0x04)

	interceptionTextBatchRunes = 128
)

type interceptionKeyboardStroke struct {
	Code        uint16
	State       uint16
	Information uint32
}

type interceptionKeyMapping struct {
	code  uint16
	flags uint16
}

// interceptionKeyboardMapper maps characters and virtual keys using the
// keyboard layout of the current foreground window.
type interceptionKeyboardMapper interface {
	MapCharacter(character rune) (interceptionKeyMapping, []interceptionKeyMapping, error)
	MapVirtualKey(vk uint16) (interceptionKeyMapping, error)
}

type interceptionStrokeSender interface {
	SendStrokes(strokes []interceptionKeyboardStroke) error
}

func interceptionStrokeForKey(key interceptionKeyMapping, down bool) interceptionKeyboardStroke {
	state := key.flags
	if !down {
		state |= interceptionKeyUp
	}
	return interceptionKeyboardStroke{
		Code:  key.code,
		State: state,
	}
}

// interceptionStrokesForMapping builds one complete, balanced key sequence.
// Modifiers are pressed before the character and released after it, in reverse
// order. This prevents a modifier from being released while its character key
// is still logically held.
func interceptionStrokesForMapping(key interceptionKeyMapping, modifiers ...interceptionKeyMapping) []interceptionKeyboardStroke {
	strokes := make([]interceptionKeyboardStroke, 0, (len(modifiers)+1)*2)
	for _, modifier := range modifiers {
		strokes = append(strokes, interceptionStrokeForKey(modifier, true))
	}
	strokes = append(strokes, interceptionStrokeForKey(key, true))
	strokes = append(strokes, interceptionStrokeForKey(key, false))
	for i := len(modifiers) - 1; i >= 0; i-- {
		strokes = append(strokes, interceptionStrokeForKey(modifiers[i], false))
	}
	return strokes
}

func interceptionStrokesForRune(character rune, mapper interceptionKeyboardMapper) ([]interceptionKeyboardStroke, error) {
	if mapper == nil {
		return nil, fmt.Errorf("keyboard layout mapper is nil")
	}
	var (
		key       interceptionKeyMapping
		modifiers []interceptionKeyMapping
		err       error
	)
	switch character {
	case '\r', '\n':
		key, err = mapper.MapVirtualKey(0x0D) // VK_RETURN
	case '\t':
		key, err = mapper.MapVirtualKey(0x09) // VK_TAB
	case '\b':
		key, err = mapper.MapVirtualKey(0x08) // VK_BACK
	default:
		key, modifiers, err = mapper.MapCharacter(character)
	}
	if err != nil {
		return nil, err
	}
	if key.code == 0 {
		return nil, fmt.Errorf("keyboard layout returned an empty scan code for %q", character)
	}
	for _, modifier := range modifiers {
		if modifier.code == 0 {
			return nil, fmt.Errorf("keyboard layout returned an empty modifier scan code for %q", character)
		}
	}
	return interceptionStrokesForMapping(key, modifiers...), nil
}

func normalizeInterceptionText(text string) string {
	return strings.ReplaceAll(text, "\r\n", "\n")
}

func interceptionStrokesForText(text string, mapper interceptionKeyboardMapper) ([]interceptionKeyboardStroke, error) {
	text = normalizeInterceptionText(text)
	if text == "" {
		return nil, nil
	}
	var strokes []interceptionKeyboardStroke
	for _, character := range text {
		characterStrokes, err := interceptionStrokesForRune(character, mapper)
		if err != nil {
			return nil, fmt.Errorf("map character %q: %w", character, err)
		}
		strokes = append(strokes, characterStrokes...)
	}
	return strokes, nil
}

func interceptionVirtualKeyForName(name string) (uint16, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	if len(key) >= 2 && key[0] == 'f' {
		var number int
		if _, err := fmt.Sscanf(key, "f%d", &number); err == nil && number >= 1 && number <= 24 && key == fmt.Sprintf("f%d", number) {
			return uint16(0x6F + number), true // VK_F1 (0x70) through VK_F24 (0x87)
		}
	}
	if len(key) == 7 && strings.HasPrefix(key, "numpad") && key[6] >= '0' && key[6] <= '9' {
		return uint16(0x60 + key[6] - '0'), true
	}

	virtualKeys := map[string]uint16{
		"escape": 0x1B, "esc": 0x1B,
		"backspace": 0x08, "tab": 0x09, "enter": 0x0D,
		"capslock": 0x14, "space": 0x20,
		"pageup": 0x21, "pgup": 0x21, "pagedown": 0x22, "pgdn": 0x22,
		"end": 0x23, "home": 0x24,
		"left": 0x25, "arrowleft": 0x25, "up": 0x26, "arrowup": 0x26,
		"right": 0x27, "arrowright": 0x27, "down": 0x28, "arrowdown": 0x28,
		"printscreen": 0x2C, "insert": 0x2D, "delete": 0x2E,
		"lshift": 0xA0, "shift": 0xA0, "rshift": 0xA1,
		"lctrl": 0xA2, "ctrl": 0xA2, "rctrl": 0xA3,
		"lalt": 0xA4, "alt": 0xA4, "ralt": 0xA5, "altgr": 0xA5,
		"lwin": 0x5B, "win": 0x5B, "rwin": 0x5C,
		"numlock": 0x90, "scrolllock": 0x91,
		"numpadmultiply": 0x6A, "numpadadd": 0x6B,
		"numpadsubtract": 0x6D, "numpaddecimal": 0x6E, "numpaddivide": 0x6F,
		"comma": 0xBC, "minus": 0xBD, "period": 0xBE,
	}
	virtualKey, ok := virtualKeys[key]
	return virtualKey, ok
}

func interceptionStrokesForKey(name string, mapper interceptionKeyboardMapper) ([]interceptionKeyboardStroke, error) {
	if mapper == nil {
		return nil, fmt.Errorf("keyboard layout mapper is nil")
	}
	if virtualKey, ok := interceptionVirtualKeyForName(name); ok {
		mapping, err := mapper.MapVirtualKey(virtualKey)
		if err != nil {
			return nil, fmt.Errorf("map key %q: %w", name, err)
		}
		if mapping.code == 0 {
			return nil, fmt.Errorf("key %q has no scan-code mapping in the active keyboard layout", name)
		}
		return interceptionStrokesForMapping(mapping), nil
	}
	if runes := []rune(strings.TrimSpace(name)); len(runes) == 1 {
		return interceptionStrokesForRune(runes[0], mapper)
	}
	return nil, fmt.Errorf("unsupported Interception key %q", name)
}

// interceptionKeyUpsForSentPrefix computes the releases required if the native
// API accepted only a prefix of a batch. Identity includes E0/E1 so left and
// right variants of the same scan code are tracked independently.
func interceptionKeyUpsForSentPrefix(strokes []interceptionKeyboardStroke, sent int) []interceptionKeyboardStroke {
	if sent <= 0 || len(strokes) == 0 {
		return nil
	}
	if sent > len(strokes) {
		sent = len(strokes)
	}

	type keyIdentity struct {
		code  uint16
		flags uint16
	}
	pressed := make(map[keyIdentity]interceptionKeyboardStroke)
	order := make([]keyIdentity, 0, sent)
	for _, stroke := range strokes[:sent] {
		identity := keyIdentity{
			code:  stroke.Code,
			flags: stroke.State & (interceptionKeyE0 | interceptionKeyE1),
		}
		if stroke.State&interceptionKeyUp != 0 {
			delete(pressed, identity)
			continue
		}
		if _, exists := pressed[identity]; !exists {
			order = append(order, identity)
		}
		pressed[identity] = stroke
	}

	releases := make([]interceptionKeyboardStroke, 0, len(pressed))
	for i := len(order) - 1; i >= 0; i-- {
		identity := order[i]
		stroke, ok := pressed[identity]
		if !ok {
			continue
		}
		stroke.State |= interceptionKeyUp
		stroke.Information = interceptionSyntheticInputTag
		releases = append(releases, stroke)
		delete(pressed, identity)
	}
	return releases
}

// sendInterceptionText sends balanced key transitions in batches. With no
// animated typing delay, one native call handles up to 128 characters. When a
// delay is configured, each character is one native call and the delay is
// applied between characters, not between key-down and key-up transitions.
func sendInterceptionText(sender interceptionStrokeSender, text string, delay time.Duration, mapper interceptionKeyboardMapper) error {
	if text == "" {
		return nil
	}
	if sender == nil {
		return fmt.Errorf("Interception stroke sender is nil")
	}

	maxRunes := interceptionTextBatchRunes
	if delay > 0 {
		maxRunes = 1
	}
	batches, err := interceptionStrokeBatchesForText(text, mapper, maxRunes)
	if err != nil {
		return err
	}

	for i, batch := range batches {
		if err := sender.SendStrokes(batch); err != nil {
			return fmt.Errorf("send Interception text batch %d/%d: %w", i+1, len(batches), err)
		}
		if delay > 0 && i+1 < len(batches) {
			time.Sleep(delay)
		}
	}
	return nil
}

func interceptionStrokeBatchesForText(text string, mapper interceptionKeyboardMapper, maxRunes int) ([][]interceptionKeyboardStroke, error) {
	text = normalizeInterceptionText(text)
	if text == "" {
		return nil, nil
	}
	if mapper == nil {
		return nil, fmt.Errorf("keyboard layout mapper is nil")
	}
	if maxRunes < 1 {
		return nil, fmt.Errorf("maximum characters per Interception batch must be positive")
	}

	var (
		batches      [][]interceptionKeyboardStroke
		batch        []interceptionKeyboardStroke
		batchRunes   int
	)
	for _, character := range text {
		characterStrokes, err := interceptionStrokesForRune(character, mapper)
		if err != nil {
			return nil, fmt.Errorf("map character %q: %w", character, err)
		}
		if batchRunes == maxRunes {
			batches = append(batches, batch)
			batch = nil
			batchRunes = 0
		}
		batch = append(batch, characterStrokes...)
		batchRunes++
	}
	if len(batch) > 0 {
		batches = append(batches, batch)
	}
	return batches, nil
}

// VkKeyScanEx returns Shift/Ctrl/Alt state bits. A state of Ctrl+Alt (6) is
// Windows' representation of AltGr: the physical key to send is Right Alt,
// which Windows translates internally to Ctrl+Alt. Sending an additional
// explicit Left Ctrl would duplicate that modifier.
func interceptionModifierVirtualKeys(shiftState uint8) ([]uint16, error) {
	if shiftState&^uint8(0x07) != 0 {
		return nil, fmt.Errorf("keyboard layout requires unsupported modifier state 0x%02X", shiftState)
	}

	var modifiers []uint16
	if shiftState&0x01 != 0 {
		modifiers = append(modifiers, 0xA0) // VK_LSHIFT
	}
	ctrl := shiftState&0x02 != 0
	alt := shiftState&0x04 != 0
	switch {
	case ctrl && alt:
		modifiers = append(modifiers, 0xA5) // VK_RMENU (AltGr)
	case ctrl:
		modifiers = append(modifiers, 0xA2) // VK_LCONTROL
	case alt:
		modifiers = append(modifiers, 0xA4) // VK_LMENU
	}
	return modifiers, nil
}

// interceptionMappingFromScanCode converts MAPVK_VK_TO_VSC_EX's result into
// the KEYBOARD_INPUT_DATA MakeCode and Interception E0/E1 state flags.
func interceptionMappingFromScanCode(scanCode uint32) (interceptionKeyMapping, error) {
	code := uint16(scanCode & 0xFF)
	prefix := uint16((scanCode >> 8) & 0xFF)
	if code == 0 {
		return interceptionKeyMapping{}, fmt.Errorf("Windows returned an empty scan code")
	}

	var flags uint16
	switch prefix {
	case 0:
	case 0xE0:
		flags = interceptionKeyE0
	case 0xE1:
		flags = interceptionKeyE1
	default:
		return interceptionKeyMapping{}, fmt.Errorf("Windows returned unsupported scan-code prefix 0x%02X", prefix)
	}
	return interceptionKeyMapping{code: code, flags: flags}, nil
}
