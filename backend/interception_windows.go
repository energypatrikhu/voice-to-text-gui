//go:build windows && cgo

package main

import (
	"fmt"
	"time"
	"unsafe"

	interceptionnative "github.com/energypatrikhu/voice-to-text-gui/backend/native/interception"
)

const modifierReleaseTimeout = 3 * time.Second

var (
	procVkKeyScanExW     = user32.NewProc("VkKeyScanExW")
	procMapVirtualKeyEx  = user32.NewProc("MapVirtualKeyExW")
	procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
)

// interceptionKeyboardBackend uses the upstream C Interception API compiled
// statically into the executable. Callers serialize operations with outputMu.
type interceptionKeyboardBackend struct {
	keyboard *interceptionnative.Keyboard
}

func newInterceptionKeyboardBackend() (*interceptionKeyboardBackend, error) {
	keyboard, err := interceptionnative.OpenKeyboard()
	if err != nil {
		return nil, err
	}
	return &interceptionKeyboardBackend{keyboard: keyboard}, nil
}

func (b *interceptionKeyboardBackend) write(data keyboardInputData) (bool, error) {
	if b == nil || b.keyboard == nil {
		return false, fmt.Errorf("Interception keyboard is closed")
	}
	return b.keyboard.Send(data.MakeCode, data.Flags, data.Extra)
}

// typer binds character-to-scan-code conversion to the active foreground
// window's keyboard layout.
func (b *interceptionKeyboardBackend) typer(inputDelay, typingDelay time.Duration) (*interceptionTyper, error) {
	if b == nil || b.keyboard == nil {
		return nil, fmt.Errorf("Interception keyboard is closed")
	}
	var layout uintptr
	if hwnd, _, _ := procGetForegroundWindow.Call(); hwnd != 0 {
		thread, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
		layout, _, _ = procGetKeyboardLayout.Call(thread)
	}
	if layout == 0 {
		layout, _, _ = procGetKeyboardLayout.Call(0)
	}
	return &interceptionTyper{
		write:       b.write,
		layout:      windowsLayout(layout),
		ready:       waitModifiersReleased,
		sleep:       time.Sleep,
		inputDelay:  inputDelay,
		typingDelay: typingDelay,
	}, nil
}

func (b *interceptionKeyboardBackend) DeviceSlot() uint32 {
	if b == nil || b.keyboard == nil {
		return 0
	}
	return b.keyboard.Slot()
}

func (b *interceptionKeyboardBackend) DeviceHardwareID() string {
	if b == nil || b.keyboard == nil {
		return ""
	}
	return b.keyboard.HardwareID()
}

func (b *interceptionKeyboardBackend) Close() error {
	if b == nil || b.keyboard == nil {
		return nil
	}
	err := b.keyboard.Close()
	b.keyboard = nil
	return err
}

func waitModifiersReleased() error {
	deadline := time.Now().Add(modifierReleaseTimeout)
	for {
		held := false
		for _, vk := range []uintptr{0x10, 0x11, 0x12, 0x5B, 0x5C} {
			state, _, _ := procGetAsyncKeyState.Call(vk)
			held = held || state&0x8000 != 0
		}
		if !held {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("Shift, Ctrl, Alt or Win still held after %s", modifierReleaseTimeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type windowsLayout uintptr

func (l windowsLayout) Char(r rune) (uint16, uint8, bool) {
	if r > 0xFFFF {
		return 0, 0, false
	}
	result, _, _ := procVkKeyScanExW.Call(uintptr(r), uintptr(l))
	encoded := uint16(result)
	if encoded == 0xFFFF {
		return 0, 0, false
	}
	vk, state := encoded&0xFF, uint8(encoded>>8)

	var keys [256]byte
	for bit, key := range []int{0x10, 0x11, 0x12} {
		if state&(1<<bit) != 0 {
			keys[key] = 0x80
		}
	}
	var output [8]uint16
	count, _, _ := procToUnicodeEx.Call(
		uintptr(vk),
		0,
		uintptr(unsafe.Pointer(&keys[0])),
		uintptr(unsafe.Pointer(&output[0])),
		uintptr(len(output)),
		4,
		uintptr(l),
	)
	return vk, state, int32(count) != -1
}

func (l windowsLayout) Scan(vk uint16) (scanKey, error) {
	const mapVKToVSCEx = 4
	scan, _, _ := procMapVirtualKeyEx.Call(uintptr(vk), mapVKToVSCEx, uintptr(l))
	return scanKeyFor(vk, uint32(scan))
}
