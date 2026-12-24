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

// interceptionStrokesForLayout converts the scan code and modifier state
// returned by VkKeyScanExW/MapVirtualKeyExW for the foreground window's HKL.
// Shift-state bits follow VkKeyScanEx: 1=Shift, 2=Ctrl, 4=Alt (AltGr).
func interceptionStrokesForLayout(scanCode uint32, modifiers uint16) ([]uint16, error) {
	if scanCode == 0 {
		return nil, fmt.Errorf("the foreground keyboard layout returned no scan code")
	}
	if modifiers&^uint16(0x07) != 0 {
		return nil, fmt.Errorf("unsupported keyboard modifier state 0x%02X", modifiers)
	}

	scan := uint16(scanCode & 0xFF)
	prefix := uint16((scanCode >> 8) & 0xFF)
	if scan == 0 || (prefix != 0 && prefix != 0xE0) {
		return nil, fmt.Errorf("unsupported extended scan code 0x%X", scanCode)
	}

	strokes := make([]uint16, 0, 4)
	if modifiers&0x02 != 0 {
		strokes = append(strokes, 0x1D) // Left Ctrl.
	}
	if modifiers&0x04 != 0 {
		if modifiers&0x02 != 0 {
			strokes = append(strokes, interceptionCode(0x38, true)) // Right Alt / AltGr.
		} else {
			strokes = append(strokes, 0x38) // Left Alt.
		}
	}
	if modifiers&0x01 != 0 {
		strokes = append(strokes, 0x2A) // Left Shift.
	}

	key := scan
	if prefix == 0xE0 {
		key = interceptionCode(scan, true)
	}
	strokes = append(strokes, key)
	return strokes, nil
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
		return nil, fmt.Errorf("character %q requires the foreground window keyboard layout", key)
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
