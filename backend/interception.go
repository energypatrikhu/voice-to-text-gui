package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Portable half of the Interception backend: turns text and key names into
// scan-code strokes. The Windows half talks to the driver.

const interceptionSyntheticInputTag uint32 = 0x56545447

func isApplicationSyntheticInput(extra uintptr) bool {
	return uint32(extra) == interceptionSyntheticInputTag
}

const (
	keyUp = uint16(0x01)
	keyE0 = uint16(0x02)
	keyE1 = uint16(0x04)

	// Pause between strokes. Games that poll once per frame can miss a key
	// that goes down and up with no gap, and bursts can overflow input queues.
	strokeGap    = 5 * time.Millisecond
	writeRetries = 5
)

// keyboardInputData mirrors the driver's KEYBOARD_INPUT_DATA (12 bytes).
type keyboardInputData struct {
	UnitID   uint16
	MakeCode uint16
	Flags    uint16
	Reserved uint16
	Extra    uint32
}

type scanKey struct{ code, flags uint16 }

type layoutMapper interface {
	// Char reports ok=false for characters that cannot be typed with one
	// chord: missing from the layout, or a dead key.
	Char(r rune) (vk uint16, shiftState uint8, ok bool)
	Scan(vk uint16) (scanKey, error)
}

type interceptionTyper struct {
	write   func(keyboardInputData) (bool, error) // false: not accepted, retry
	layout  layoutMapper
	ready   func() error       // blocks until no modifier is held
	unicode func(string) error // fallback for characters not on the layout
	sleep   func(time.Duration)
}

func (t *interceptionTyper) Text(text string, delay time.Duration) error {
	for i, r := range []rune(strings.ReplaceAll(text, "\r\n", "\n")) {
		if i > 0 {
			t.sleep(max(delay, strokeGap))
		}
		if err := t.char(r); err != nil {
			return fmt.Errorf("type %q: %w", r, err)
		}
	}
	return nil
}

func (t *interceptionTyper) char(r rune) error {
	if err := t.ready(); err != nil {
		return err
	}
	var (
		vk    uint16
		state uint8
		ok    = true
	)
	switch r {
	case '\r', '\n':
		vk = 0x0D
	case '\t':
		vk = 0x09
	case '\b':
		vk = 0x08
	default:
		vk, state, ok = t.layout.Char(r)
	}
	// Bits above Ctrl/Alt/Shift are IME-specific states we cannot reproduce.
	if !ok || state > 7 {
		return t.unicode(string(r))
	}

	var vks []uint16
	if state&1 != 0 {
		vks = append(vks, 0xA0) // left Shift
	}
	switch state & 6 {
	case 6:
		vks = append(vks, 0xA5) // AltGr
	case 2:
		vks = append(vks, 0xA2)
	case 4:
		vks = append(vks, 0xA4)
	}
	return t.tap(append(vks, vk)...)
}

// Key taps one named key, such as "enter", "f8" or "a".
func (t *interceptionTyper) Key(name string) error {
	if vk, ok := virtualKeyForName(name); ok {
		if err := t.ready(); err != nil {
			return err
		}
		return t.tap(vk)
	}
	if r := []rune(strings.TrimSpace(name)); len(r) == 1 {
		return t.char(r[0])
	}
	return fmt.Errorf("unsupported key %q", name)
}

func (t *interceptionTyper) scans(vks []uint16) ([]scanKey, error) {
	var keys []scanKey
	for _, vk := range vks {
		if vk == 0x13 { // Pause is a two-key E1 sequence
			keys = append(keys, scanKey{0x1D, keyE1}, scanKey{0x45, 0})
			continue
		}
		key, err := t.layout.Scan(vk)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// tap presses the keys in order and releases them in reverse. Whatever was
// pressed is released even if a write fails part way.
func (t *interceptionTyper) tap(vks ...uint16) (err error) {
	keys, err := t.scans(vks)
	if err != nil {
		return err
	}
	pressed := 0
	defer func() {
		for i := pressed - 1; i >= 0; i-- {
			t.sleep(strokeGap)
			err = errors.Join(err, t.send(keys[i], keyUp))
		}
	}()
	for i, key := range keys {
		if i > 0 {
			t.sleep(strokeGap)
		}
		if err := t.send(key, 0); err != nil {
			return err
		}
		pressed++
	}
	return nil
}

func (t *interceptionTyper) send(key scanKey, state uint16) error {
	data := keyboardInputData{MakeCode: key.code, Flags: key.flags | state, Extra: interceptionSyntheticInputTag}
	for attempt := 0; attempt < writeRetries; attempt++ {
		ok, err := t.write(data)
		if err != nil || ok {
			return err
		}
		t.sleep(strokeGap)
	}
	return fmt.Errorf("driver did not accept scan code 0x%02X", key.code)
}

// scanKeyFor converts a MAPVK_VK_TO_VSC_EX result. Windows often omits the E0
// prefix for navigation keys, which would turn arrows into numpad digits.
func scanKeyFor(vk uint16, scan uint32) (scanKey, error) {
	if vk == 0x2C { // Print Screen
		return scanKey{0x37, keyE0}, nil
	}
	key := scanKey{code: uint16(scan & 0xFF)}
	if key.code == 0 {
		return scanKey{}, fmt.Errorf("no scan code for virtual key 0x%02X", vk)
	}
	switch {
	case vk == 0x90: // Num Lock is not extended on the wire
	case scan>>8 == 0xE0,
		vk >= 0x21 && vk <= 0x28, // PageUp..Down arrow
		vk == 0x2D, vk == 0x2E,   // Insert, Delete
		vk == 0x5B, vk == 0x5C, // Windows keys
		vk == 0x6F, vk == 0xA3, vk == 0xA5: // numpad /, right Ctrl, right Alt
		key.flags = keyE0
	}
	return key, nil
}

var namedVirtualKeys = map[string]uint16{
	"backspace": 0x08, "tab": 0x09, "enter": 0x0D, "pausebreak": 0x13,
	"capslock": 0x14, "escape": 0x1B, "esc": 0x1B, "space": 0x20,
	"pageup": 0x21, "pgup": 0x21, "pagedown": 0x22, "pgdn": 0x22,
	"end": 0x23, "home": 0x24, "left": 0x25, "arrowleft": 0x25,
	"up": 0x26, "arrowup": 0x26, "right": 0x27, "arrowright": 0x27,
	"down": 0x28, "arrowdown": 0x28, "printscreen": 0x2C,
	"insert": 0x2D, "delete": 0x2E, "win": 0x5B, "lwin": 0x5B, "rwin": 0x5C,
	"numpadmultiply": 0x6A, "numpadadd": 0x6B, "numpadsubtract": 0x6D,
	"numpaddecimal": 0x6E, "numpaddivide": 0x6F,
	"numlock": 0x90, "scrolllock": 0x91,
	"shift": 0xA0, "lshift": 0xA0, "rshift": 0xA1,
	"ctrl": 0xA2, "lctrl": 0xA2, "rctrl": 0xA3,
	"alt": 0xA4, "lalt": 0xA4, "ralt": 0xA5, "altgr": 0xA5,
	"comma": 0xBC, "minus": 0xBD, "period": 0xBE,
}

func virtualKeyForName(name string) (uint16, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if vk, ok := namedVirtualKeys[name]; ok {
		return vk, true
	}
	if rest, ok := strings.CutPrefix(name, "numpad"); ok {
		n, err := strconv.Atoi(rest)
		return uint16(0x60 + n), err == nil && n >= 0 && n <= 9
	}
	if rest, ok := strings.CutPrefix(name, "f"); ok {
		n, err := strconv.Atoi(rest)
		return uint16(0x6F + n), err == nil && n >= 1 && n <= 24
	}
	return 0, false
}
