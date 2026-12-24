//go:build windows

package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	interceptionMaxKeyboards = 10
	interceptionKeyDown      = uint16(0)
	interceptionKeyUp        = uint16(1)
)

// interceptionKeyboardStroke matches InterceptionKeyStroke exactly.
type interceptionKeyboardStroke struct {
	Code        uint16
	State       uint16
	Information uint32
}

// interceptionKeyboardBackend deliberately mirrors node-interception's
// keyboard selection and send path instead of using winput's device filter.
// The legacy helper selects the first keyboard slot with a hardware ID,
// including virtual HID devices, and sends one stroke per interception_send.
type interceptionKeyboardBackend struct {
	dll             *syscall.LazyDLL
	createContext   *syscall.LazyProc
	destroyContext  *syscall.LazyProc
	getHardwareID  *syscall.LazyProc
	send            *syscall.LazyProc
	context         uintptr
	device          uintptr
}

func newInterceptionKeyboardBackend(dllPath string) (*interceptionKeyboardBackend, error) {
	dll := syscall.NewLazyDLL(dllPath)
	if err := dll.Load(); err != nil {
		return nil, fmt.Errorf("load Interception DLL %s: %w", dllPath, err)
	}

	backend := &interceptionKeyboardBackend{
		dll:            dll,
		createContext:  dll.NewProc("interception_create_context"),
		destroyContext: dll.NewProc("interception_destroy_context"),
		getHardwareID:  dll.NewProc("interception_get_hardware_id"),
		send:           dll.NewProc("interception_send"),
	}
	for name, proc := range map[string]*syscall.LazyProc{
		"interception_create_context":  backend.createContext,
		"interception_destroy_context": backend.destroyContext,
		"interception_get_hardware_id": backend.getHardwareID,
		"interception_send":            backend.send,
	} {
		if err := proc.Find(); err != nil {
			_ = dll.Release()
			return nil, fmt.Errorf("resolve Interception function %s: %w", name, err)
		}
	}

	context, _, callErr := backend.createContext.Call()
	if context == 0 {
		_ = dll.Release()
		if callErr != nil && callErr != syscall.Errno(0) {
			return nil, fmt.Errorf("create Interception context: %w", callErr)
		}
		return nil, fmt.Errorf("create Interception context failed")
	}
	backend.context = context

	// node-interception.getKeyboards() scans slots 1..10 and returns devices
	// whose getHardwareId() result is non-null. Preserve that exact ordering
	// and selection behavior rather than filtering device types or DDHID IDs.
	for slot := uintptr(1); slot <= interceptionMaxKeyboards; slot++ {
		var hardwareID [500]uint16
		length, _, _ := backend.getHardwareID.Call(
			backend.context,
			slot,
			uintptr(unsafe.Pointer(&hardwareID[0])),
			unsafe.Sizeof(hardwareID),
		)
		runtime.KeepAlive(&hardwareID)
		if length > 0 && length <= unsafe.Sizeof(hardwareID) {
			backend.device = slot
			break
		}
	}

	if backend.device == 0 {
		_ = backend.Close()
		return nil, fmt.Errorf("Interception did not report a connected keyboard device")
	}
	return backend, nil
}

func (b *interceptionKeyboardBackend) DeviceSlot() uint32 {
	if b == nil {
		return 0
	}
	return uint32(b.device)
}

func (b *interceptionKeyboardBackend) SendKey(code, state uint16) error {
	if b == nil || b.context == 0 || b.device == 0 {
		return fmt.Errorf("Interception keyboard backend is not initialized")
	}

	stroke := interceptionKeyboardStroke{
		Code:  code,
		State: state,
	}
	sent, _, callErr := b.send.Call(
		b.context,
		b.device,
		uintptr(unsafe.Pointer(&stroke)),
		1,
	)
	runtime.KeepAlive(&stroke)
	if sent == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("interception_send keyboard stroke 0x%04X/state 0x%04X: %w", code, state, callErr)
		}
		return fmt.Errorf("interception_send rejected keyboard stroke 0x%04X/state 0x%04X", code, state)
	}
	return nil
}

func (b *interceptionKeyboardBackend) Close() error {
	if b == nil {
		return nil
	}

	if b.context != 0 {
		b.destroyContext.Call(b.context)
		b.context = 0
	}
	b.device = 0
	if b.dll != nil {
		err := b.dll.Release()
		b.dll = nil
		return err
	}
	return nil
}
