//go:build windows

package main

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

// The driver is used directly through its device objects, so no
// interception.dll is needed. Values come from library/interception.c.
const (
	ioctlInterceptionWrite      = 0x222080
	ioctlInterceptionHardwareID = 0x222200
	interceptionMaxKeyboards    = 10

	modifierReleaseTimeout = 3 * time.Second
)

var (
	procVkKeyScanExW     = user32.NewProc("VkKeyScanExW")
	procMapVirtualKeyEx  = user32.NewProc("MapVirtualKeyExW")
	procToUnicodeEx      = user32.NewProc("ToUnicodeEx")
	procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
)

// interceptionKeyboardBackend is not safe for concurrent use; callers hold
// windowsPlatform.outputMu.
type interceptionKeyboardBackend struct {
	handle     syscall.Handle
	slot       uint32
	hardwareID string
}

func newInterceptionKeyboardBackend() (*interceptionKeyboardBackend, error) {
	b := &interceptionKeyboardBackend{handle: syscall.InvalidHandle}
	return b, b.open()
}

// open selects the first keyboard slot that has a device attached.
func (b *interceptionKeyboardBackend) open() error {
	_ = b.Close()
	var lastErr error
	for i := 0; i < interceptionMaxKeyboards; i++ {
		path, err := syscall.UTF16PtrFromString(fmt.Sprintf(`\\.\interception%02d`, i))
		if err != nil {
			return err
		}
		handle, err := syscall.CreateFile(path, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, 0, 0)
		if err != nil {
			lastErr = err
			continue
		}
		if id := hardwareID(handle); id != "" {
			b.handle, b.slot, b.hardwareID = handle, uint32(i+1), id
			return nil
		}
		_ = syscall.CloseHandle(handle)
	}
	if lastErr != nil {
		return fmt.Errorf("open Interception keyboard: %w", lastErr)
	}
	return fmt.Errorf("Interception did not report a connected keyboard")
}

func hardwareID(handle syscall.Handle) string {
	var buffer [500]uint16
	var size uint32
	err := syscall.DeviceIoControl(handle, ioctlInterceptionHardwareID, nil, 0,
		(*byte)(unsafe.Pointer(&buffer[0])), uint32(unsafe.Sizeof(buffer)), &size, nil)
	if err != nil || size == 0 {
		return ""
	}
	return syscall.UTF16ToString(buffer[:])
}

func (b *interceptionKeyboardBackend) write(data keyboardInputData) (bool, error) {
	var written uint32
	size := uint32(unsafe.Sizeof(data))
	err := syscall.DeviceIoControl(b.handle, ioctlInterceptionWrite,
		(*byte)(unsafe.Pointer(&data)), size, nil, 0, &written, nil)
	if err != nil {
		return false, fmt.Errorf("write to Interception driver: %w", err)
	}
	return written == size, nil
}

// typer binds the driver to the layout of the current foreground window.
func (b *interceptionKeyboardBackend) typer() (*interceptionTyper, error) {
	// The keyboard may have been unplugged or moved since the last call.
	if b.handle == syscall.InvalidHandle || hardwareID(b.handle) == "" {
		if err := b.open(); err != nil {
			return nil, err
		}
	}
	var layout uintptr
	if hwnd, _, _ := procGetForegroundWindow.Call(); hwnd != 0 {
		thread, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
		layout, _, _ = procGetKeyboardLayout.Call(thread)
	}
	if layout == 0 { // console windows report none
		layout, _, _ = procGetKeyboardLayout.Call(0)
	}
	return &interceptionTyper{
		write:   b.write,
		layout:  windowsLayout(layout),
		ready:   waitModifiersReleased,
		unicode: func(text string) error { return sendUnicodeText(text, 0) },
		sleep:   time.Sleep,
	}, nil
}

func (b *interceptionKeyboardBackend) DeviceSlot() uint32       { return b.slot }
func (b *interceptionKeyboardBackend) DeviceHardwareID() string { return b.hardwareID }

func (b *interceptionKeyboardBackend) Close() error {
	if b.handle == syscall.InvalidHandle {
		return nil
	}
	err := syscall.CloseHandle(b.handle)
	b.handle = syscall.InvalidHandle
	return err
}

// waitModifiersReleased keeps a held shortcut or sprint key from changing the
// typed characters.
func waitModifiersReleased() error {
	deadline := time.Now().Add(modifierReleaseTimeout)
	for {
		held := false
		for _, vk := range []uintptr{0x10, 0x11, 0x12, 0x5B, 0x5C} { // Shift, Ctrl, Alt, Win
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

	// ToUnicodeEx returns -1 for a dead key. Flag 4 leaves the keyboard state
	// untouched (Windows 10 1607+).
	var keys [256]byte
	for bit, key := range []int{0x10, 0x11, 0x12} {
		if state&(1<<bit) != 0 {
			keys[key] = 0x80
		}
	}
	var out [8]uint16
	n, _, _ := procToUnicodeEx.Call(uintptr(vk), 0, uintptr(unsafe.Pointer(&keys[0])),
		uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)), 4, uintptr(l))
	return vk, state, int32(n) != -1
}

func (l windowsLayout) Scan(vk uint16) (scanKey, error) {
	const mapVKToVSCEx = 4
	scan, _, _ := procMapVirtualKeyEx.Call(uintptr(vk), mapVKToVSCEx, uintptr(l))
	return scanKeyFor(vk, uint32(scan))
}
