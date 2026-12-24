//go:build windows

package main

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const interceptionMaxKeyboards = 10

type interceptionKeyIdentity struct {
	code  uint16
	flags uint16
}

// interceptionKeyboardBackend owns one native Interception context and the
// selected keyboard device. All send and close operations are serialized.
type interceptionKeyboardBackend struct {
	mu            sync.Mutex
	dll           *syscall.DLL
	createContext *syscall.Proc
	destroyContext *syscall.Proc
	getHardwareID *syscall.Proc
	send          *syscall.Proc
	context       uintptr
	device        uintptr
	hardwareID    string
	pressed       map[interceptionKeyIdentity]interceptionKeyboardStroke
	pressedOrder  []interceptionKeyIdentity
}

func newInterceptionKeyboardBackend(dllPath string) (*interceptionKeyboardBackend, error) {
	dll, err := syscall.LoadDLL(dllPath)
	if err != nil {
		return nil, fmt.Errorf("load Interception DLL %s: %w", dllPath, err)
	}

	backend := &interceptionKeyboardBackend{
		dll:     dll,
		pressed: make(map[interceptionKeyIdentity]interceptionKeyboardStroke),
	}
	resolve := func(name string) (*syscall.Proc, error) {
		proc, findErr := dll.FindProc(name)
		if findErr != nil {
			_ = dll.Release()
			backend.dll = nil
			return nil, fmt.Errorf("resolve Interception function %s: %w", name, findErr)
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
		backend.dll = nil
		if callErr != nil && callErr != syscall.Errno(0) {
			return nil, fmt.Errorf("create Interception context: %w", callErr)
		}
		return nil, fmt.Errorf("create Interception context failed")
	}
	backend.context = context

	// Interception assigns keyboard devices IDs 1..10. Select the first
	// connected keyboard, matching the node-hardware reference implementation.
	for slot := uintptr(1); slot <= interceptionMaxKeyboards; slot++ {
		var hardwareID [500]uint16
		length, _, _ := backend.getHardwareID.Call(
			backend.context,
			slot,
			uintptr(unsafe.Pointer(&hardwareID[0])),
			unsafe.Sizeof(hardwareID),
		)
		runtime.KeepAlive(&hardwareID)

		if length == 0 || length > unsafe.Sizeof(hardwareID) {
			continue
		}
		units := int(length / 2)
		if units > len(hardwareID) {
			units = len(hardwareID)
		}
		id := strings.TrimRight(string(utf16.Decode(hardwareID[:units])), "\x00")
		if id == "" {
			continue
		}
		backend.device = slot
		backend.hardwareID = id
		break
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
	b.mu.Lock()
	defer b.mu.Unlock()
	return uint32(b.device)
}

func (b *interceptionKeyboardBackend) DeviceHardwareID() string {
	if b == nil {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hardwareID
}

// sendStrokesRaw performs exactly one interception_send call. The native API
// returns the number of KEYBOARD_INPUT_DATA records accepted, not a byte count.
func (b *interceptionKeyboardBackend) sendStrokesRaw(strokes []interceptionKeyboardStroke) (int, error) {
	if len(strokes) == 0 {
		return 0, nil
	}
	if b == nil || b.context == 0 || b.device == 0 || b.send == nil {
		return 0, fmt.Errorf("Interception keyboard backend is not initialized")
	}
	// The upstream C implementation allocates nstroke * sizeof(KEYBOARD_INPUT_DATA).
	// KEYBOARD_INPUT_DATA is 12 bytes on both supported Windows architectures.
	if uint64(len(strokes)) > uint64(^uint32(0))/12 {
		return 0, fmt.Errorf("Interception batch is too large")
	}

	sent, _, callErr := b.send.Call(
		b.context,
		b.device,
		uintptr(unsafe.Pointer(&strokes[0])),
		uintptr(len(strokes)),
	)
	runtime.KeepAlive(strokes)
	runtime.KeepAlive(b)

	count := int(sent)
	if count > len(strokes) {
		return len(strokes), fmt.Errorf("interception_send returned an invalid count (%d for %d strokes)", count, len(strokes))
	}
	if count != len(strokes) {
		err := fmt.Errorf("interception_send wrote %d of %d keyboard strokes", count, len(strokes))
		if callErr != nil && callErr != syscall.Errno(0) {
			err = errors.Join(err, callErr)
		}
		return count, err
	}
	return count, nil
}

func (b *interceptionKeyboardBackend) trackSentStrokes(strokes []interceptionKeyboardStroke, sent int) {
	if sent < 0 {
		sent = 0
	}
	if sent > len(strokes) {
		sent = len(strokes)
	}

	for _, stroke := range strokes[:sent] {
		identity := interceptionKeyIdentity{
			code:  stroke.Code,
			flags: stroke.State & (interceptionKeyE0 | interceptionKeyE1),
		}
		if stroke.State&interceptionKeyUp != 0 {
			delete(b.pressed, identity)
			continue
		}
		if _, exists := b.pressed[identity]; !exists {
			b.pressedOrder = append(b.pressedOrder, identity)
		}
		b.pressed[identity] = stroke
	}
	b.compactPressedOrder()
}

func (b *interceptionKeyboardBackend) compactPressedOrder() {
	if len(b.pressedOrder) <= len(b.pressed)*2+32 {
		return
	}
	compacted := make([]interceptionKeyIdentity, 0, len(b.pressed))
	seen := make(map[interceptionKeyIdentity]bool, len(b.pressed))
	for _, identity := range b.pressedOrder {
		if _, stillPressed := b.pressed[identity]; !stillPressed || seen[identity] {
			continue
		}
		seen[identity] = true
		compacted = append(compacted, identity)
	}
	b.pressedOrder = compacted
}

func (b *interceptionKeyboardBackend) pendingKeyUps() []interceptionKeyboardStroke {
	releases := make([]interceptionKeyboardStroke, 0, len(b.pressed))
	seen := make(map[interceptionKeyIdentity]bool, len(b.pressed))
	for i := len(b.pressedOrder) - 1; i >= 0; i-- {
		identity := b.pressedOrder[i]
		stroke, ok := b.pressed[identity]
		if !ok || seen[identity] {
			continue
		}
		seen[identity] = true
		stroke.State |= interceptionKeyUp
		stroke.Information = interceptionSyntheticInputTag
		releases = append(releases, stroke)
	}
	return releases
}

// releasePressedLocked retries partial release writes so an interrupted batch
// cannot silently leave Shift, Ctrl, AltGr, or a character key held.
func (b *interceptionKeyboardBackend) releasePressedLocked() error {
	var lastErr error
	for attempt := 0; attempt < 3 && len(b.pressed) > 0; attempt++ {
		releases := b.pendingKeyUps()
		if len(releases) == 0 {
			break
		}
		sent, err := b.sendStrokesRaw(releases)
		b.trackSentStrokes(releases, sent)
		if err != nil {
			lastErr = err
		}
		if sent == 0 {
			break
		}
	}
	if len(b.pressed) == 0 {
		return nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("the driver did not confirm the key releases")
	}
	return fmt.Errorf("could not release %d pressed Interception key(s): %w", len(b.pressed), lastErr)
}

func (b *interceptionKeyboardBackend) SendStrokes(strokes []interceptionKeyboardStroke) error {
	if len(strokes) == 0 {
		return nil
	}
	if b == nil {
		return fmt.Errorf("Interception keyboard backend is nil")
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.context == 0 || b.device == 0 {
		return fmt.Errorf("Interception keyboard backend is not initialized")
	}

	// Do not start a new sequence while a previous partial send has an
	// unconfirmed key release.
	if len(b.pressed) > 0 {
		if err := b.releasePressedLocked(); err != nil {
			return fmt.Errorf("release keys left by the previous Interception send: %w", err)
		}
	}

	outbound := append([]interceptionKeyboardStroke(nil), strokes...)
	for i := range outbound {
		outbound[i].Information = interceptionSyntheticInputTag
	}

	sent, sendErr := b.sendStrokesRaw(outbound)
	b.trackSentStrokes(outbound, sent)
	if sendErr == nil {
		return nil
	}

	cleanupErr := b.releasePressedLocked()
	if cleanupErr != nil {
		return errors.Join(sendErr, fmt.Errorf("recover Interception key state: %w", cleanupErr))
	}
	return sendErr
}

func (b *interceptionKeyboardBackend) Close() error {
	if b == nil {
		return nil
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	var closeErr error
	if b.context != 0 {
		if err := b.releasePressedLocked(); err != nil {
			closeErr = errors.Join(closeErr, err)
		}
		b.destroyContext.Call(b.context)
		b.context = 0
	}
	b.device = 0
	b.hardwareID = ""
	b.pressed = nil
	b.pressedOrder = nil
	if b.dll != nil {
		if err := b.dll.Release(); err != nil {
			closeErr = errors.Join(closeErr, err)
		}
		b.dll = nil
	}
	return closeErr
}
