package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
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
)

type interceptionKeyboardStroke struct {
	Code        uint16
	State       uint16
	Information uint32
}

// The rune tables below preserve the Hungarian physical-layout mapping from
// @energypatrikhu/node-hardware 0.0.12. E0/E1 prefixes are Interception state
// flags; they must never be packed into the scan-code value.
type interceptionKeyMapping struct {
	code  uint16
	flags uint16
}

type interceptionStrokeSender interface {
	SendStrokes(strokes []interceptionKeyboardStroke) error
}

func interceptionStrokeForKey(key interceptionKeyMapping, down bool) interceptionKeyboardStroke {
	state := key.flags
	if !down {
		state |= interceptionKeyUp
	}
	return interceptionKeyboardStroke{Code: key.code, State: state}
}

func interceptionStrokesForMapping(key interceptionKeyMapping, modifiers ...interceptionKeyMapping) []interceptionKeyboardStroke {
	strokes := make([]interceptionKeyboardStroke, 0, (len(modifiers)+1)*2)
	for _, modifier := range modifiers {
		strokes = append(strokes, interceptionStrokeForKey(modifier, true))
	}
	strokes = append(strokes, interceptionStrokeForKey(key, true))
	// Match node-hardware's two-phase sequence: release modifiers first,
	// then release the character key.
	for i := len(modifiers) - 1; i >= 0; i-- {
		strokes = append(strokes, interceptionStrokeForKey(modifiers[i], false))
	}
	strokes = append(strokes, interceptionStrokeForKey(key, false))
	return strokes
}

var interceptionHungarianKeyMap = map[rune]uint16{
	'0': 0x29, '1': 0x02, '2': 0x03, '3': 0x04, '4': 0x05,
	'5': 0x06, '6': 0x07, '7': 0x08, '8': 0x09, '9': 0x0A,
	'a': 0x1E, 'á': 0x28, 'b': 0x30, 'c': 0x2E, 'd': 0x20,
	'e': 0x12, 'é': 0x27, 'f': 0x21, 'g': 0x22, 'h': 0x23,
	'i': 0x17, 'í': 0x56, 'j': 0x24, 'k': 0x25, 'l': 0x26,
	'm': 0x32, 'n': 0x31, 'o': 0x18, 'ő': 0x1A, 'ö': 0x0B,
	'ó': 0x0D, 'p': 0x19, 'q': 0x10, 'r': 0x13, 's': 0x1F,
	't': 0x14, 'u': 0x16, 'ú': 0x1B, 'ű': 0x2B, 'ü': 0x0C,
	'v': 0x2F, 'w': 0x11, 'x': 0x2D, 'y': 0x2C, 'z': 0x15,
	',': 0x33, '.': 0x34, '-': 0x35, ' ': 0x39,
	'\t': 0x0F, '\n': 0x1C,
}

var interceptionHungarianShiftMap = map[rune]rune{
	'A': 'a', 'Á': 'á', 'B': 'b', 'C': 'c', 'D': 'd', 'E': 'e',
	'É': 'é', 'F': 'f', 'G': 'g', 'H': 'h', 'I': 'i', 'Í': 'í',
	'J': 'j', 'K': 'k', 'L': 'l', 'M': 'm', 'N': 'n', 'O': 'o',
	'Ó': 'ó', 'Ö': 'ö', 'Ő': 'ő', 'P': 'p', 'Q': 'q', 'R': 'r',
	'S': 's', 'T': 't', 'U': 'u', 'Ú': 'ú', 'Ü': 'ü', 'Ű': 'ű',
	'V': 'v', 'W': 'w', 'X': 'x', 'Y': 'y', 'Z': 'z',
}

var interceptionHungarianShiftSpecial = map[rune]rune{
	'"': '2', '_': '-', ':': '.', '!': '4', '?': ',', '\'': '1',
	'(': '8', ')': '9', '§': '0', '/': '6', '%': '5', '+': '3', '=': '7',
}

var interceptionHungarianAltGrSpecial = map[rune]rune{
	';': ',', '[': 'f', ']': 'g', '{': 'b', '}': 'n', '@': 'v',
	'*': '-', '\\': 'q', '&': 'c', '#': 'x', '`': '7', '´': '9',
	'^': '3', '˘': '4', '˙': '8', '¨': 'ü', '˝': 'ö', '¸': 'ó',
	'˛': '6', 'ˇ': '2', '°': '5', '÷': 'ő', '×': 'ú', '<': 'í',
	'>': 'y', '|': 'w', '~': '1', '¤': 'ű', '$': 'é', '€': 'u',
	'ä': 'a', 'Ä': 'e', 'Đ': 'd', 'đ': 's', 'Í': 'i', 'í': 'j',
	'ł': 'k', 'Ł': 'l', 'ß': 'á',
}

func interceptionMappingForRune(character rune) (interceptionKeyMapping, []interceptionKeyMapping, error) {
	if code, ok := interceptionHungarianKeyMap[character]; ok {
		return interceptionKeyMapping{code: code}, nil, nil
	}
	if base, ok := interceptionHungarianShiftMap[character]; ok {
		code, exists := interceptionHungarianKeyMap[base]
		if !exists {
			return interceptionKeyMapping{}, nil, fmt.Errorf("missing base key mapping for %q", character)
		}
		return interceptionKeyMapping{code: code}, []interceptionKeyMapping{{code: 0x2A}}, nil
	}
	if base, ok := interceptionHungarianShiftSpecial[character]; ok {
		code, exists := interceptionHungarianKeyMap[base]
		if !exists {
			return interceptionKeyMapping{}, nil, fmt.Errorf("missing shifted key mapping for %q", character)
		}
		return interceptionKeyMapping{code: code}, []interceptionKeyMapping{{code: 0x2A}}, nil
	}
	if base, ok := interceptionHungarianAltGrSpecial[character]; ok {
		code, exists := interceptionHungarianKeyMap[base]
		if !exists {
			return interceptionKeyMapping{}, nil, fmt.Errorf("missing AltGr base key mapping for %q", character)
		}
		return interceptionKeyMapping{code: code}, []interceptionKeyMapping{{code: 0x38, flags: interceptionKeyE0}}, nil
	}
	if code, ok := interceptionHungarianKeyMap[unicode.ToLower(character)]; ok {
		return interceptionKeyMapping{code: code}, nil, nil
	}
	return interceptionKeyMapping{}, nil, fmt.Errorf("no Hungarian keyboard mapping for character %q", character)
}

func interceptionStrokesForRune(character rune) ([]interceptionKeyboardStroke, error) {
	key, modifiers, err := interceptionMappingForRune(character)
	if err != nil {
		return nil, err
	}
	return interceptionStrokesForMapping(key, modifiers...), nil
}

func interceptionStrokesForText(text string) ([]interceptionKeyboardStroke, error) {
	var strokes []interceptionKeyboardStroke
	for _, character := range text {
		characterStrokes, err := interceptionStrokesForRune(character)
		if err != nil {
			return nil, err
		}
		strokes = append(strokes, characterStrokes...)
	}
	return strokes, nil
}

// interceptionKeyUpsForSentPrefix computes the releases required when
// interception_send reports that only a prefix of a batch reached the driver.
// This prevents an interrupted batch from leaving Shift/AltGr or a character
// logically held down.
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

func sendInterceptionStrokes(sender interceptionStrokeSender, strokes []interceptionKeyboardStroke) error {
	if len(strokes) == 0 {
		return nil
	}
	if sender == nil {
		return fmt.Errorf("Interception stroke sender is nil")
	}
	return sender.SendStrokes(strokes)
}

func sendInterceptionText(sender interceptionStrokeSender, text string, delay time.Duration) error {
	if text == "" {
		return nil
	}
	if sender == nil {
		return fmt.Errorf("Interception stroke sender is nil")
	}

	runes := []rune(text)
	for i, character := range runes {
		strokes, err := interceptionStrokesForRune(character)
		if err != nil {
			return fmt.Errorf("Interception cannot emulate %q on the Hungarian keyboard layout: %w", character, err)
		}

		// Each character has an equal number of key-down and key-up strokes.
		// Send the two phases separately so the target can observe the key as
		// pressed before it receives the release.
		phaseLength := len(strokes) / 2
		keyDown, keyUp := strokes[:phaseLength], strokes[phaseLength:]
		if err := sender.SendStrokes(keyDown); err != nil {
			cleanupErr := sender.SendStrokes(keyUp)
			if cleanupErr != nil {
				return errors.Join(
					fmt.Errorf("send Interception key-down for %q: %w", character, err),
					fmt.Errorf("release Interception keys after key-down failure: %w", cleanupErr),
				)
			}
			return fmt.Errorf("send Interception key-down for %q: %w", character, err)
		}

		// Even with animated typing disabled, keep a real press interval.
		// Without it, applications that poll key state can miss the press or
		// release, especially for Shift and AltGr.
		time.Sleep(time.Millisecond)
		if err := sender.SendStrokes(keyUp); err != nil {
			// Retry the full release sequence: this sender call does not know
			// about keys pressed by the preceding key-down call.
			cleanupErr := sender.SendStrokes(keyUp)
			if cleanupErr != nil {
				return errors.Join(
					fmt.Errorf("send Interception key-up for %q: %w", character, err),
					fmt.Errorf("retry Interception key release: %w", cleanupErr),
				)
			}
			return fmt.Errorf("send Interception key-up for %q: %w", character, err)
		}

		pause := delay
		if pause <= 0 {
			pause = time.Millisecond
		}
		if i+1 < len(runes) {
			time.Sleep(pause)
		} else if delay <= 0 {
			// Let the final key-up reach the target before another input action.
			time.Sleep(time.Millisecond)
		}
	}
	return nil
}

var interceptionNamedKeys = map[string]interceptionKeyMapping{
	"escape": {code: 0x01}, "esc": {code: 0x01},
	"backspace": {code: 0x0E}, "tab": {code: 0x0F}, "enter": {code: 0x1C},
	"capslock": {code: 0x3A}, "space": {code: 0x39}, "insert": {code: 0x52, flags: interceptionKeyE0},
	"home": {code: 0x47, flags: interceptionKeyE0}, "pageup": {code: 0x49, flags: interceptionKeyE0},
	"pgup": {code: 0x49, flags: interceptionKeyE0}, "pagedown": {code: 0x51, flags: interceptionKeyE0},
	"pgdn": {code: 0x51, flags: interceptionKeyE0}, "end": {code: 0x4F, flags: interceptionKeyE0},
	"delete": {code: 0x53, flags: interceptionKeyE0},
	"left": {code: 0x4B, flags: interceptionKeyE0}, "arrowleft": {code: 0x4B, flags: interceptionKeyE0},
	"leftarrow": {code: 0x4B, flags: interceptionKeyE0},
	"up": {code: 0x48, flags: interceptionKeyE0}, "arrowup": {code: 0x48, flags: interceptionKeyE0},
	"uparrow": {code: 0x48, flags: interceptionKeyE0},
	"right": {code: 0x4D, flags: interceptionKeyE0}, "arrowright": {code: 0x4D, flags: interceptionKeyE0},
	"rightarrow": {code: 0x4D, flags: interceptionKeyE0},
	"down": {code: 0x50, flags: interceptionKeyE0}, "arrowdown": {code: 0x50, flags: interceptionKeyE0},
	"downarrow": {code: 0x50, flags: interceptionKeyE0},
	"ctrl": {code: 0x1D}, "lctrl": {code: 0x1D}, "rctrl": {code: 0x1D, flags: interceptionKeyE0},
	"shift": {code: 0x2A}, "lshift": {code: 0x2A}, "rshift": {code: 0x36},
	"alt": {code: 0x38}, "lalt": {code: 0x38}, "altgr": {code: 0x38, flags: interceptionKeyE0},
	"win": {code: 0x5B, flags: interceptionKeyE0}, "lwin": {code: 0x5B, flags: interceptionKeyE0},
	"context": {code: 0x5D, flags: interceptionKeyE0},
	"numlock": {code: 0x45}, "scrolllock": {code: 0x46},
	"printscreen": {code: 0x37, flags: interceptionKeyE0},
	"numpadmultiply": {code: 0x37}, "numpadadd": {code: 0x4E}, "numpadsubtract": {code: 0x4A},
	"numpaddecimal": {code: 0x53}, "numpaddivide": {code: 0x35, flags: interceptionKeyE0},
	"numpad0": {code: 0x52}, "numpad1": {code: 0x4F}, "numpad2": {code: 0x50},
	"numpad3": {code: 0x51}, "numpad4": {code: 0x4B}, "numpad5": {code: 0x4C},
	"numpad6": {code: 0x4D}, "numpad7": {code: 0x47}, "numpad8": {code: 0x48},
	"numpad9": {code: 0x49},
	"comma": {code: 0x33}, "minus": {code: 0x35}, "period": {code: 0x34},
	"prtsc": {code: 0x37, flags: interceptionKeyE0}, "scrlk": {code: 0x46},
}

func interceptionStrokesForKey(name string) ([]interceptionKeyboardStroke, error) {
	trimmed := strings.TrimSpace(name)
	key := strings.ToLower(trimmed)
	if mapping, ok := interceptionNamedKeys[key]; ok {
		return interceptionStrokesForMapping(mapping), nil
	}
	if strings.HasPrefix(key, "f") {
		var number int
		if _, err := fmt.Sscanf(key, "f%d", &number); err == nil && number >= 1 && number <= 12 {
			code := uint16(0x3A + number)
			if number == 11 {
				code = 0x57
			} else if number == 12 {
				code = 0x58
			}
			return interceptionStrokesForMapping(interceptionKeyMapping{code: code}), nil
		}
	}
	if len([]rune(trimmed)) == 1 {
		return interceptionStrokesForRune([]rune(trimmed)[0])
	}
	return nil, fmt.Errorf("unsupported Interception key %q", name)
}
