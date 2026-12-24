package main

import (
	"fmt"
	"strings"
	"unicode"
)

// Interception key values use Set-1 scan codes. The high byte 0xE0 marks
// an extended key; github.com/rpdg/winput/hid translates that to E0 state.
func interceptionCode(scan uint16, extended bool) uint16 {
	if extended {
		return 0xE000 | scan
	}
	return scan
}

// The text map below is a direct Go port of @energypatrikhu/node-hardware
// 0.0.12's src/keycode.ts. That implementation deliberately targets the
// Hungarian physical keyboard layout. Keep its scan codes and modifier
// precedence intact: ordinary keys, Shift, then AltGr.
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

// interceptionStrokesForRune reproduces node-hardware's translateToKeyCodes.
// Modifier strokes are returned before the character stroke. Their key-up
// events must be sent in that same order, matching the original implementation.
func interceptionStrokesForRune(char rune) ([]uint16, error) {
	if code, ok := interceptionHungarianKeyMap[char]; ok {
		return []uint16{code}, nil
	}
	if base, ok := interceptionHungarianShiftMap[char]; ok {
		return []uint16{0x2A, interceptionHungarianKeyMap[base]}, nil
	}
	if base, ok := interceptionHungarianShiftSpecial[char]; ok {
		return []uint16{0x2A, interceptionHungarianKeyMap[base]}, nil
	}
	if base, ok := interceptionHungarianAltGrSpecial[char]; ok {
		// node-hardware encodes AltGr as the E0-prefixed Right Alt key only.
		return []uint16{interceptionCode(0x38, true), interceptionHungarianKeyMap[base]}, nil
	}
	if code, ok := interceptionHungarianKeyMap[unicode.ToLower(char)]; ok {
		return []uint16{code}, nil
	}
	return nil, fmt.Errorf("no node-hardware Hungarian keyboard mapping for character %q", char)
}

var interceptionNamedKeys = map[string][]uint16{
	"escape": {0x01}, "esc": {0x01},
	"backspace": {0x0E}, "tab": {0x0F}, "enter": {0x1C},
	"capslock": {0x3A}, "space": {0x39}, "insert": {0x52}, "home": {0x47}, "pageup": {0x49}, "pgup": {0x49}, "pagedown": {0xE051}, "pgdn": {0xE051},
	"end": {0xE04F}, "delete": {0xE053},
	"left": {0xE04B}, "arrowleft": {0xE04B}, "leftarrow": {0xE04B},
	"up": {0xE048}, "arrowup": {0xE048}, "uparrow": {0xE048},
	"right": {0xE04D}, "arrowright": {0xE04D}, "rightarrow": {0xE04D},
	"down": {0xE050}, "arrowdown": {0xE050}, "downarrow": {0xE050},
	"ctrl": {0x1D}, "lctrl": {0x1D}, "rctrl": {0xE01D},
	"shift": {0x2A}, "lshift": {0x2A}, "rshift": {0x36},
	"alt": {0x38}, "lalt": {0x38}, "altgr": {0xE038}, "win": {0xE05B}, "lwin": {0xE05B}, "context": {0xE05D},
	"numlock": {0x45}, "scrolllock": {0x46}, "printscreen": {0x37}, "pausebreak": {0x1D},
	"numpadmultiply": {0x37}, "numpadadd": {0x4E}, "numpadsubtract": {0x4A},
	"numpaddecimal": {0x53}, "numpaddivide": {0xE035},
	"numpad0": {0x52}, "numpad1": {0x4F}, "numpad2": {0x50}, "numpad3": {0x51},
	"numpad4": {0x4B}, "numpad5": {0x4C}, "numpad6": {0x4D}, "numpad7": {0x47},
	"numpad8": {0x48}, "numpad9": {0x49},
	"comma": {0x33}, "minus": {0x35}, "period": {0x34},
	"prtsc": {0x37}, "scrlk": {0x46}, "pause": {0x1D},
}

func interceptionStrokesForKey(name string) ([]uint16, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if codes, ok := interceptionNamedKeys[key]; ok {
		return append([]uint16(nil), codes...), nil
	}
	if len([]rune(name)) == 1 {
		return interceptionStrokesForRune([]rune(name)[0])
	}
	if strings.HasPrefix(key, "f") {
		var n int
		if _, err := fmt.Sscanf(key, "f%d", &n); err == nil && n >= 1 && n <= 12 {
			if n <= 10 {
				return []uint16{uint16(0x3A + n)}, nil
			}
			if n == 11 {
				return []uint16{0x57}, nil
			}
			return []uint16{0x58}, nil
		}
	}
	return nil, fmt.Errorf("unsupported Interception key %q", name)
}
