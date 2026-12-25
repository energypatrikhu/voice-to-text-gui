//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

)

const (
	keyeventKeyup   = 0x0002
	keyeventUnicode = 0x0004
)

var procSendInput = user32.NewProc("SendInput")

type keyboardInput struct {
	VK    uint16
	Scan  uint16
	Flags uint32
	Time  uint32
	Extra uintptr
}

type winInput struct {
	Type uint32
	_    uint32
	Data [32]byte
}

func (p *windowsPlatform) TypeText(text string) error {
	if text == "" {
		return nil
	}
	p.outputMu.Lock()
	defer p.outputMu.Unlock()

	config := p.service.configSnapshot()
	output := nestedMap(config, "output")
	textMode := normalizeTextInputMode(output["textMode"])
	inputDelay, typingDelay := keyboardOutputDelays(config)

	switch p.keyboardBackend {
	case "interception":
		if p.interceptionInput == nil {
			return fmt.Errorf("Interception is selected but its winput HID backend is unavailable; install the driver and restart Windows if requested")
		}
		if textMode == "pasted" {
			desktop, err := p.interceptionInput.Desktop()
			if err != nil {
				return err
			}
			finishSynthetic := beginApplicationSyntheticInput()
			defer finishSynthetic()
			return desktop.PasteByClipboard(text)
		}
		target, err := p.interceptionTarget()
		if err != nil {
			return err
		}
		finishSynthetic := beginApplicationSyntheticInput()
		defer finishSynthetic()
		// winput owns key mapping and HID timing. The optional interval is
		// the inter-character gap; per-key hold time remains library-defined.
		return typeInterceptionText(target, text, inputDelay, typingDelay)
	case "winapi":
		if textMode == "pasted" {
			return p.pasteTextWinAPI(text, inputDelay)
		}
		return sendUnicodeText(text, inputDelay, typingDelay)
	default:
		return fmt.Errorf("unknown keyboard backend %q", p.keyboardBackend)
	}
}
func (p *windowsPlatform) SendKey(key string) error {
	p.outputMu.Lock()
	defer p.outputMu.Unlock()

	inputDelay, _ := keyboardOutputDelays(p.service.configSnapshot())
	switch p.keyboardBackend {
	case "interception":
		if p.interceptionInput == nil {
			return fmt.Errorf("Interception is selected but its winput HID backend is unavailable; install the driver and restart Windows if requested")
		}
		target, err := p.interceptionTarget()
		if err != nil {
			return err
		}
		finishSynthetic := beginApplicationSyntheticInput()
		defer finishSynthetic()

		// For printable characters let winput.Type apply its own Shift mapping.
		// Special keys use the library's typed Key constants.
		if key == " " {
			return typeInterceptionText(target, key, inputDelay, 0)
		}
		trimmed := strings.TrimSpace(key)
		if len([]rune(trimmed)) == 1 {
			return typeInterceptionText(target, trimmed, inputDelay, 0)
		}
		mapped, ok := interceptionKeyForName(trimmed)
		if !ok {
			return fmt.Errorf("unsupported key %q by winput", key)
		}
		return target.Press(mapped, inputDelay)
	case "winapi":
		return p.sendInputKey(key, inputDelay)
	default:
		return fmt.Errorf("unknown keyboard backend %q", p.keyboardBackend)
	}
}
func (p *windowsPlatform) sendInputKey(key string, inputDelay time.Duration) error {
	name := strings.ToLower(strings.TrimSpace(key))
	vk, ok := map[string]uint16{
		"enter": vkReturn, "escape": vkEscape, "space": vkSpace,
		"tab": vkTab, "backspace": vkBack, "delete": vkDelete, "insert": vkInsert,
		"home": vkHome, "end": vkEnd, "pageup": vkPrior, "pagedown": vkNext,
		"left": vkLeft, "arrowleft": vkLeft, "right": vkRight, "arrowright": vkRight,
		"up": vkUp, "arrowup": vkUp, "down": vkDown, "arrowdown": vkDown,
		"capslock": vkCapital, "ctrl": vkControl, "shift": vkShift, "alt": vkMenu,
		"win": vkLWin, "numlock": 0x90, "scrolllock": 0x91,
		"printscreen": 0x2C, "pausebreak": 0x13,
		"numpadmultiply": 0x6A, "numpadadd": 0x6B,
		"numpadsubtract": 0x6D, "numpaddecimal": 0x6E, "numpaddivide": 0x6F,
	}[name]

	if !ok && strings.HasPrefix(name, "f") {
		if number, err := strconv.Atoi(strings.TrimPrefix(name, "f")); err == nil && number >= 1 && number <= 24 {
			if number <= 12 {
				vk = vkF1 + uint16(number-1)
			} else {
				vk = uint16(0x7C + number - 13)
			}
			ok = true
		}
	}
	if !ok && strings.HasPrefix(name, "numpad") {
		if number, err := strconv.Atoi(strings.TrimPrefix(name, "numpad")); err == nil && number >= 0 && number <= 9 {
			vk = vkNumpad0 + uint16(number)
			ok = true
		}
	}
	if !ok && len([]rune(key)) == 1 {
		character := []rune(key)[0]
		if character >= 'a' && character <= 'z' {
			vk = uint16(character - 'a' + 'A')
			ok = true
		} else if character >= 'A' && character <= 'Z' {
			vk = uint16(character)
			return sendKeyboardInputsWithDelay([]keyboardInput{
				keyInput(vkShift, true), keyInput(vk, true),
				keyInput(vk, false), keyInput(vkShift, false),
			}, inputDelay)
		} else if character >= '0' && character <= '9' {
			vk = uint16(character)
			ok = true
		}
	}
	if !ok {
		return fmt.Errorf("unsupported key %q", key)
	}
	return sendKeyboardInputsWithDelay([]keyboardInput{keyInput(vk, true), keyInput(vk, false)}, inputDelay)
}

func keyInput(vk uint16, down bool) keyboardInput {
	flags := uint32(0)
	if !down {
		flags = keyeventKeyup
	}
	return keyboardInput{VK: vk, Flags: flags, Extra: uintptr(interceptionSyntheticInputTag)}
}

func unicodeKeyboardInputs(text string) []keyboardInput {
	if text == "" {
		return nil
	}
	units := utf16.Encode([]rune(text))
	inputs := make([]keyboardInput, 0, len(units)*2)
	for _, unit := range units {
		inputs = append(inputs,
			keyboardInput{Scan: unit, Flags: keyeventUnicode, Extra: uintptr(interceptionSyntheticInputTag)},
			keyboardInput{Scan: unit, Flags: keyeventUnicode | keyeventKeyup, Extra: uintptr(interceptionSyntheticInputTag)},
		)
	}
	return inputs
}

func sendUnicodeText(text string, inputDelay, typingDelay time.Duration) error {
	characters := []rune(text)
	for index, character := range characters {
		// Unicode input is emitted as complete UTF-16 code units. Surrogate
		// pairs remain adjacent and share the same per-character typing delay.
		for _, unit := range utf16.Encode([]rune{character}) {
			inputs := []keyboardInput{
				{Scan: unit, Flags: keyeventUnicode, Extra: uintptr(interceptionSyntheticInputTag)},
				{Scan: unit, Flags: keyeventUnicode | keyeventKeyup, Extra: uintptr(interceptionSyntheticInputTag)},
			}
			if err := sendKeyboardInputsWithDelay(inputs, inputDelay); err != nil {
				return err
			}
		}
		if index+1 < len(characters) && typingDelay > 0 {
			time.Sleep(typingDelay)
		}
	}
	return nil
}

func sendKeyboardInputsWithDelay(inputs []keyboardInput, delay time.Duration) error {
	if delay <= 0 {
		return sendKeyboardInputs(inputs)
	}
	for index, input := range inputs {
		if err := sendKeyboardInputs([]keyboardInput{input}); err != nil {
			return err
		}
		if index+1 < len(inputs) {
			time.Sleep(delay)
		}
	}
	return nil
}

func sendKeyboardInputs(inputs []keyboardInput) error {
	if len(inputs) == 0 {
		return nil
	}
	native := make([]winInput, len(inputs))
	for i, input := range inputs {
		native[i].Type = 1
		binary.LittleEndian.PutUint16(native[i].Data[0:2], input.VK)
		binary.LittleEndian.PutUint16(native[i].Data[2:4], input.Scan)
		binary.LittleEndian.PutUint32(native[i].Data[4:8], input.Flags)
		binary.LittleEndian.PutUint32(native[i].Data[8:12], input.Time)
		binary.LittleEndian.PutUint64(native[i].Data[16:24], uint64(input.Extra))
	}
	sent, _, _ := procSendInput.Call(
		uintptr(len(native)),
		uintptr(unsafe.Pointer(&native[0])),
		unsafe.Sizeof(native[0]),
	)
	runtime.KeepAlive(&native)
	if int(sent) != len(native) {
		err := syscall.GetLastError()
		if err != nil {
			return fmt.Errorf("SendInput inserted %d of %d keyboard events: %w", sent, len(native), err)
		}
		return fmt.Errorf("SendInput inserted %d of %d keyboard events; input may be blocked by Windows integrity levels", sent, len(native))
	}
	return nil
}
