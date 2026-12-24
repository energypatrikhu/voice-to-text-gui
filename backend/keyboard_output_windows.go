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
	interceptionTextBatchRunes = 128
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

func (p *windowsPlatform) TypeText(text string, delay time.Duration) error {
	if text == "" {
		return nil
	}
	p.outputMu.Lock()
	defer p.outputMu.Unlock()

	switch p.keyboardBackend {
	case "interception":
		if !p.interceptionActive || p.interceptionBackend == nil {
			return fmt.Errorf("Interception is selected but its driver is unavailable; install the driver and restart Windows if requested")
		}
		return p.typeTextInterception(text, delay)
	case "winapi":
		return sendUnicodeText(text, delay)
	default:
		return fmt.Errorf("unknown keyboard backend %q", p.keyboardBackend)
	}
}

func (p *windowsPlatform) typeTextInterception(text string, delay time.Duration) error {
	runes := []rune(text)
	fallbackCount := 0

	if delay > 0 {
		for i, character := range runes {
			strokes, mapErr := interceptionStrokesForRune(character)
			if mapErr != nil {
				if err := sendUnicodeText(string(character), 0); err != nil {
					return fmt.Errorf("send unmapped character %q through Unicode fallback: %w", character, err)
				}
				fallbackCount++
			} else if err := p.interceptionBackend.SendStrokes(strokes); err != nil {
				return fmt.Errorf("send Interception character %q: %w", character, err)
			}
			if i+1 < len(runes) {
				time.Sleep(delay)
			}
		}
		p.logInterceptionUnicodeFallback(fallbackCount)
		return nil
	}

	for offset := 0; offset < len(runes); {
		if _, mapErr := interceptionStrokesForRune(runes[offset]); mapErr == nil {
			strokes := make([]interceptionKeyboardStroke, 0, interceptionTextBatchRunes*4)
			runeCount := 0
			for offset < len(runes) && runeCount < interceptionTextBatchRunes {
				characterStrokes, err := interceptionStrokesForRune(runes[offset])
				if err != nil {
					break
				}
				strokes = append(strokes, characterStrokes...)
				runeCount++
				offset++
			}
			if err := p.interceptionBackend.SendStrokes(strokes); err != nil {
				return fmt.Errorf("send Interception batch (%d characters): %w", runeCount, err)
			}
			continue
		}

		start := offset
		for offset < len(runes) {
			if _, err := interceptionStrokesForRune(runes[offset]); err == nil {
				break
			}
			offset++
		}
		segment := string(runes[start:offset])
		if err := sendUnicodeText(segment, 0); err != nil {
			return fmt.Errorf("send unmapped Unicode segment %q: %w", segment, err)
		}
		fallbackCount += offset - start
	}

	p.logInterceptionUnicodeFallback(fallbackCount)
	return nil
}

func (p *windowsPlatform) logInterceptionUnicodeFallback(count int) {
	if count > 0 {
		p.service.log(
			fmt.Sprintf("Used Unicode SendInput for %d character(s) not covered by the Interception key map", count),
			"Info",
			false,
		)
	}
}

func (p *windowsPlatform) SendKey(key string) error {
	p.outputMu.Lock()
	defer p.outputMu.Unlock()

	switch p.keyboardBackend {
	case "interception":
		if !p.interceptionActive || p.interceptionBackend == nil {
			return fmt.Errorf("Interception is selected but its driver is unavailable; install the driver and restart Windows if requested")
		}
		strokes, err := interceptionStrokesForKey(key)
		if err != nil {
			return err
		}
		return p.interceptionBackend.SendStrokes(strokes)
	case "winapi":
		return p.sendInputKey(key)
	default:
		return fmt.Errorf("unknown keyboard backend %q", p.keyboardBackend)
	}
}

func (p *windowsPlatform) sendInputKey(key string) error {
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
			return sendKeyboardInputs([]keyboardInput{
				keyInput(vkShift, true), keyInput(vk, true),
				keyInput(vk, false), keyInput(vkShift, false),
			})
		} else if character >= '0' && character <= '9' {
			vk = uint16(character)
			ok = true
		}
	}
	if !ok {
		return fmt.Errorf("unsupported key %q", key)
	}
	return sendKeyboardInputs([]keyboardInput{keyInput(vk, true), keyInput(vk, false)})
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

func sendUnicodeText(text string, delay time.Duration) error {
	if text == "" {
		return nil
	}
	if delay <= 0 {
		return sendKeyboardInputs(unicodeKeyboardInputs(text))
	}
	runes := []rune(text)
	for i, character := range runes {
		if err := sendKeyboardInputs(unicodeKeyboardInputs(string(character))); err != nil {
			return fmt.Errorf("send Unicode character U+%04X: %w", character, err)
		}
		if i+1 < len(runes) {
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
