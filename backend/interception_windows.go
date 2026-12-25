//go:build windows

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rpdg/winput"
)

const (
	interceptionKeyF13         winput.Key = 0x64
	interceptionKeyF14         winput.Key = 0x65
	interceptionKeyF15         winput.Key = 0x66
	interceptionKeyF16         winput.Key = 0x67
	interceptionKeyF17         winput.Key = 0x68
	interceptionKeyF18         winput.Key = 0x69
	interceptionKeyF19         winput.Key = 0x6A
	interceptionKeyF20         winput.Key = 0x6B
	interceptionKeyF21         winput.Key = 0x6C
	interceptionKeyF22         winput.Key = 0x6D
	interceptionKeyF23         winput.Key = 0x6E
	interceptionKeyF24         winput.Key = 0x76
	interceptionKeyPrintScreen winput.Key = 0xE037
)

var interceptionNamedKeys = map[string]winput.Key{
	"backspace": winput.KeyBkSp, "tab": winput.KeyTab, "enter": winput.KeyEnter,
	"comma": winput.KeyComma, "minus": winput.KeyMinus, "period": winput.KeyDot,
	"escape": winput.KeyEsc, "esc": winput.KeyEsc, "space": winput.KeySpace,
	"pageup": winput.KeyPageUp, "pgup": winput.KeyPageUp,
	"pagedown": winput.KeyPageDown, "pgdn": winput.KeyPageDown,
	"end": winput.KeyEnd, "home": winput.KeyHome,
	"left": winput.KeyLeft, "arrowleft": winput.KeyLeft,
	"up": winput.KeyArrowUp, "arrowup": winput.KeyArrowUp,
	"right": winput.KeyRight, "arrowright": winput.KeyRight,
	"down": winput.KeyArrowDown, "arrowdown": winput.KeyArrowDown,
	"printscreen": interceptionKeyPrintScreen,
	"insert": winput.KeyInsert, "delete": winput.KeyDelete,
	"win": winput.KeyLWin, "lwin": winput.KeyLWin, "rwin": winput.KeyRWin,
	"capslock": winput.KeyCaps, "numlock": winput.KeyNumLock, "scrolllock": winput.KeyScroll,
	"shift": winput.KeyShift, "lshift": winput.KeyLeftShift, "rshift": winput.KeyRightShift,
	"ctrl": winput.KeyCtrl, "lctrl": winput.KeyLeftCtrl, "rctrl": winput.KeyRightCtrl,
	"alt": winput.KeyAlt, "lalt": winput.KeyLeftAlt, "ralt": winput.KeyRightAlt,
	"numpadmultiply": winput.KeyNumpadMultiply,
	"numpadadd": winput.KeyNumpadAdd,
	"numpadsubtract": winput.KeyNumpadSubtract,
	"numpaddecimal": winput.KeyNumpadDecimal,
	"numpaddivide": winput.KeyNumpadDivide,
	"numpadenter": winput.KeyNumpadEnter,
}

var interceptionFunctionKeys = [...]winput.Key{
	winput.KeyF1, winput.KeyF2, winput.KeyF3, winput.KeyF4,
	winput.KeyF5, winput.KeyF6, winput.KeyF7, winput.KeyF8,
	winput.KeyF9, winput.KeyF10, winput.KeyF11, winput.KeyF12,
	interceptionKeyF13, interceptionKeyF14, interceptionKeyF15, interceptionKeyF16,
	interceptionKeyF17, interceptionKeyF18, interceptionKeyF19, interceptionKeyF20,
	interceptionKeyF21, interceptionKeyF22, interceptionKeyF23, interceptionKeyF24,
}

var interceptionNumpadKeys = [...]winput.Key{
	winput.KeyNumpad0, winput.KeyNumpad1, winput.KeyNumpad2, winput.KeyNumpad3,
	winput.KeyNumpad4, winput.KeyNumpad5, winput.KeyNumpad6, winput.KeyNumpad7,
	winput.KeyNumpad8, winput.KeyNumpad9,
}

func interceptionKeyForName(name string) (winput.Key, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if key, ok := interceptionNamedKeys[name]; ok {
		return key, true
	}
	if rest, ok := strings.CutPrefix(name, "f"); ok {
		n, err := strconv.Atoi(rest)
		if err == nil && n >= 1 && n <= len(interceptionFunctionKeys) {
			return interceptionFunctionKeys[n-1], true
		}
	}
	if rest, ok := strings.CutPrefix(name, "numpad"); ok {
		n, err := strconv.Atoi(rest)
		if err == nil && n >= 0 && n < len(interceptionNumpadKeys) {
			return interceptionNumpadKeys[n], true
		}
	}
	return 0, false
}

func (p *windowsPlatform) newInterceptionInput() (*winput.Input, error) {
	if len(bundledInterceptionDLL) == 0 {
		return nil, fmt.Errorf("the Interception runtime DLL is not embedded; run scripts/prepare-interception-runtime.ps1 and rebuild the application")
	}
	if p.service == nil || p.service.dataDir == "" {
		return nil, fmt.Errorf("application data directory is not available for the Interception runtime")
	}

	runtimeDir := filepath.Join(p.service.dataDir, "runtime")
	if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
		return nil, fmt.Errorf("create Interception runtime directory: %w", err)
	}
	libraryPath := filepath.Join(runtimeDir, "interception.dll")
	existing, readErr := os.ReadFile(libraryPath)
	if readErr != nil || !bytes.Equal(existing, bundledInterceptionDLL) {
		if err := os.WriteFile(libraryPath, bundledInterceptionDLL, 0o600); err != nil {
			return nil, fmt.Errorf("extract Interception runtime DLL: %w", err)
		}
	}

	winput.SetHIDLibraryPath(libraryPath)
	input, err := winput.NewInput(winput.BackendHID)
	if err != nil {
		return nil, fmt.Errorf("initialize winput HID backend: %w", err)
	}
	return input, nil
}

func (p *windowsPlatform) interceptionTarget() (*winput.WindowInput, error) {
	if p.interceptionInput == nil {
		return nil, fmt.Errorf("Interception is selected but the winput HID backend is not initialized")
	}
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return nil, fmt.Errorf("there is no foreground window to receive keyboard input")
	}
	target := &winput.Window{HWND: hwnd}
	if !target.IsValid() {
		return nil, fmt.Errorf("the foreground window is no longer valid")
	}
	return p.interceptionInput.ForWindow(target)
}
