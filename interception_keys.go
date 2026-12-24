package main

import (
	"fmt"
	"strings"
)

// Interception key values use Set-1 scan codes. The high byte 0xE0 marks
// an extended key; github.com/rpdg/winput/hid translates that to E0 state.
func interceptionCode(scan uint16, extended bool) uint16 {
	if extended {
		return 0xE000 | scan
	}
	return scan
}

var interceptionBaseKeys = map[rune]uint16{
	'0': 0x29, '1': 0x02, '2': 0x03, '3': 0x04, '4': 0x05,
	'5': 0x06, '6': 0x07, '7': 0x08, '8': 0x09, '9': 0x0A,
	'a': 0x1E, 'á': 0x28, 'b': 0x30, 'c': 0x2E, 'd': 0x20,
	'e': 0x12, 'é': 0x27, 'f': 0x21, 'g': 0x22, 'h': 0x23,
	'i': 0x17, 'í': 0x56, 'j': 0x24, 'k': 0x25, 'l': 0x26,
	'm': 0x32, 'n': 0x31, 'o': 0x18, 'ő': 0x1A, 'ö': 0x0B,
	'ó': 0x0D, 'p': 0x19, 'q': 0x10, 'r': 0x13, 's': 0x1F,
	't': 0x14, 'u': 0x16, 'ú': 0x1B, 'ű': 0x2B, 'ü': 0x0C,
	'v': 0x2F, 'w': 0x11, 'x': 0x2D, 'y': 0x2C, 'z': 0x15,
	',': 0x33, '.': 0x34, '-': 0x35,
	' ': 0x39, '\t': 0x0F, '\n': 0x1C,
}

var interceptionShiftCharacters = map[rune]rune{
	'A':'a', 'Á':'á', 'B':'b', 'C':'c', 'D':'d', 'E':'e', 'É':'é',
	'F':'f', 'G':'g', 'H':'h', 'I':'i', 'Í':'í', 'J':'j', 'K':'k',
	'L':'l', 'M':'m', 'N':'n', 'O':'o', 'Ó':'ó', 'Ö':'ö', 'Ő':'ő',
	'P':'p', 'Q':'q', 'R':'r', 'S':'s', 'T':'t', 'U':'u', 'Ú':'ú',
	'Ü':'ü', 'Ű':'ű', 'V':'v', 'W':'w', 'X':'x', 'Y':'y', 'Z':'z',
}

var interceptionShiftSpecial = map[rune]rune{
	'"':'2', '_':'-', ':':'.', '!':'4', '?':',', '\'':'1',
	'(':'8', ')':'9', '§':'0', '/':'6', '%':'5', '+':'3', '=':'7',
}

var interceptionAltGrSpecial = map[rune]rune{
	';':',', '[':'f', ']':'g', '{':'b', '}':'n', '@':'v', '*':'-',
	'\\':'q', '&':'c', '#':'x', '`':'7', '´':'9', '^':'3',
	'˘':'4', '˙':'8', '¨':'ü', '˝':'ö', '¸':'ó', '˛':'6', 'ˇ':'2',
	'°':'5', '÷':'ő', '×':'ú', '<':'í', '>':'y', '|':'w', '~':'1',
	'¤':'ű', '$':'é', '€':'u', 'ä':'a', 'Ä':'e', 'Đ':'d', 'đ':'s',
	'Í':'i', 'í':'j', 'ł':'k', 'Ł':'l', 'ß':'á',
}

func interceptionStrokesForRune(char rune) ([]uint16, error) {
	if code, ok := interceptionBaseKeys[char]; ok {
		return []uint16{code}, nil
	}
	if base, ok := interceptionShiftCharacters[char]; ok {
		code, exists := interceptionBaseKeys[base]
		if !exists {
			return nil, fmt.Errorf("no Interception scan-code mapping for %q", char)
		}
		return []uint16{0x2A, code}, nil
	}
	if base, ok := interceptionShiftSpecial[char]; ok {
		code, exists := interceptionBaseKeys[base]
		if !exists {
			return nil, fmt.Errorf("no Interception scan-code mapping for shifted character %q", char)
		}
		return []uint16{0x2A, code}, nil
	}
	if base, ok := interceptionAltGrSpecial[char]; ok {
		code, exists := interceptionBaseKeys[base]
		if !exists {
			return nil, fmt.Errorf("no Interception scan-code mapping for AltGr character %q", char)
		}
		return []uint16{interceptionCode(0x38, true), code}, nil
	}
	if code, ok := interceptionBaseKeys[rune(strings.ToLower(string(char))[0])]; ok && strings.ToLower(string(char)) != string(char) {
		return []uint16{code}, nil
	}
	return nil, fmt.Errorf("Interception does not have a scan-code mapping for %q (U+%04X)", char, char)
}

var interceptionNamedKeys = map[string][]uint16{
	"escape": {0x01}, "esc": {0x01},
	"backspace": {0x0E}, "tab": {0x0F}, "enter": {0x1C},
	"capslock": {0x3A}, "space": {0x39}, "insert": {0x52},
	"home": {0x47}, "pageup": {0x49}, "pagedown": {interceptionCode(0x51, true)},
	"end": {interceptionCode(0x4F, true)}, "delete": {interceptionCode(0x53, true)},
	"left": {interceptionCode(0x4B, true)}, "arrowleft": {interceptionCode(0x4B, true)},
	"up": {interceptionCode(0x48, true)}, "arrowup": {interceptionCode(0x48, true)},
	"right": {interceptionCode(0x4D, true)}, "arrowright": {interceptionCode(0x4D, true)},
	"down": {interceptionCode(0x50, true)}, "arrowdown": {interceptionCode(0x50, true)},
	"ctrl": {0x1D}, "shift": {0x2A}, "alt": {0x38}, "win": {interceptionCode(0x5B, true)},
	"numlock": {0x45}, "scrolllock": {0x46}, "printscreen": {0x37}, "pausebreak": {0x1D},
	"numpadmultiply": {0x37}, "numpadadd": {0x4E}, "numpadsubtract": {0x4A},
	"numpaddecimal": {0x53}, "numpaddivide": {interceptionCode(0x35, true)},
	"numpad0": {0x52}, "numpad1": {0x4F}, "numpad2": {0x50}, "numpad3": {0x51},
	"numpad4": {0x4B}, "numpad5": {0x4C}, "numpad6": {0x4D}, "numpad7": {0x47},
	"numpad8": {0x48}, "numpad9": {0x49},
	"comma": {0x33}, "minus": {0x35}, "period": {0x34},
	"prtSc": {0x37}, "scrLk": {0x46}, "pause": {0x1D},
}

func interceptionStrokesForKey(name string) ([]uint16, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if codes, ok := interceptionNamedKeys[key]; ok {
		return append([]uint16(nil), codes...), nil
	}
	if len([]rune(key)) == 1 {
		return interceptionStrokesForRune([]rune(key)[0])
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
