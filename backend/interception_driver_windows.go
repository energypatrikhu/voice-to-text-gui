//go:build windows

package main

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	interceptionMaxKeyboards = 10
)

// interceptionKeyboardBackend owns one native Interception context and one
// selected keyboard device. Sending is serialized by windowsPlatform.outputMu.
type interceptionKeyboardBackend struct {
	dll             *syscall.DLL
	createContext   *syscall.Proc
	destroyContext  *syscall.Proc
	getHardwareID  *syscall.Proc
	send            *syscall.Proc
	context         uintptr
	device          uintptr
}

func newInterceptionKeyboardBackend(dllPath string) (*interceptionKeyboardBackend, error) {
	dll, err := syscall.LoadDLL(dllPath)
	if err != nil {
		return nil, fmt.Errorf("load Interception DLL %s: %w", dllPath, err)
	}

	backend := &interceptionKeyboardBackend{dll: dll}
	resolve := func(name string) (*syscall.Proc, error) {
		proc, err := dll.FindProc(name)
		if err != nil {
			_ = dll.Release()
			return nil, fmt.Errorf("resolve Interception function %s: %w", name, err)
		}
		return proc, nil
	}

	if backend.createContext, err = resolve("interception_create_context"); err != nil {
		return nil, err
	}
	if backend.destroyContext, err = resolve("interception_destroy_context"); err != nil {
		return nil, err
	}
	if backend.getHardwareID, err = resolve("interception_get_hardware_id"); err != nil {
		return nil, err
	}
	if backend.send, err = resolve("interception_send"); err != nil {
		return nil, err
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

	// Device IDs 1..10 are keyboard slots in the upstream Interception API.
	// Match node-hardware's established behavior: choose the first slot that
	// reports a hardware ID. This context only sends strokes, so it deliberately
	// does not install a receive filter that could capture or block real input.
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

// SendStrokes submits an array of keyboard strokes in one interception_send
// call. The native API accepts multiple strokes and returns the number written.
func (b *interceptionKeyboardBackend) sendStrokesRaw(strokes []interceptionKeyboardStroke) (int, error) {
	if len(strokes) == 0 {
		return 0, nil
	}
	sent, _, callErr := b.send.Call(
		b.context,
		b.device,
		uintptr(unsafe.Pointer(&strokes[0])),
		uintptr(len(strokes)),
	)
	runtime.KeepAlive(strokes)
	if int(sent) != len(strokes) {
		err := fmt.Errorf("interception_send wrote %d of %d keyboard strokes", sent, len(strokes))
		if callErr != nil && callErr != syscall.Errno(0) {
			err = errors.Join(err, callErr)
		}
		return int(sent), err
	}
	return int(sent), nil
}

func (b *interceptionKeyboardBackend) SendStrokes(strokes []interceptionKeyboardStroke) error {
	if len(strokes) == 0 {
		return nil
	}
	if b == nil || b.context == 0 || b.device == 0 {
		return fmt.Errorf("Interception keyboard backend is not initialized")
	}

	// The information field is forwarded to KEYBOARD_INPUT_DATA.ExtraInformation
	// by the upstream DLL. The low-level keyboard hook uses it to distinguish
	// our own generated events from physical/user input.
	outbound := append([]interceptionKeyboardStroke(nil), strokes...)
	for i := range outbound {
		outbound[i].Information = interceptionSyntheticInputTag
	}

	sent, sendErr := b.sendStrokesRaw(outbound)
	if sendErr == nil {
		return nil
	}

	cleanup := interceptionKeyUpsForSentPrefix(outbound, sent)
	if len(cleanup) == 0 {
		return sendErr
	}
	if _, cleanupErr := b.sendStrokesRaw(cleanup); cleanupErr != nil {
		return errors.Join(sendErr, fmt.Errorf("release keys after partial Interception batch: %w", cleanupErr))
	}
	return sendErr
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
