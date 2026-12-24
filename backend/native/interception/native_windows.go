//go:build windows && cgo

package interceptionnative

/*
#cgo CFLAGS: -DINTERCEPTION_STATIC
#cgo LDFLAGS: -luser32
#include <windows.h>
#include "interception.h"

static int send_key(InterceptionContext context, InterceptionDevice device,
                    unsigned short code, unsigned short state,
                    unsigned int information) {
    InterceptionKeyStroke stroke = {code, state, information};
    return interception_send(context, device,
        (const InterceptionStroke *)&stroke, 1);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const hardwareIDBufferSize = 500

// Keyboard owns an upstream Interception API context and one selected keyboard.
// A Keyboard must not be copied.
type Keyboard struct {
	mu         sync.Mutex
	context    C.InterceptionContext
	device     C.InterceptionDevice
	slot       uint32
	hardwareID string
}

// OpenKeyboard creates the upstream Interception context and selects the first
// keyboard device reporting a hardware ID.
func OpenKeyboard() (*Keyboard, error) {
	context := C.interception_create_context()
	if context == nil {
		return nil, errors.New("create Interception context: driver unavailable or inaccessible")
	}

	for device := 1; device <= int(C.INTERCEPTION_MAX_KEYBOARD); device++ {
		var buffer [hardwareIDBufferSize]uint16
		size := C.interception_get_hardware_id(
			context,
			C.InterceptionDevice(device),
			unsafe.Pointer(&buffer[0]),
			C.uint(unsafe.Sizeof(buffer)),
		)
		if size == 0 || uint64(size) > uint64(unsafe.Sizeof(buffer)) {
			continue
		}
		hardwareID := windows.UTF16ToString(buffer[:])
		if hardwareID == "" {
			continue
		}
		return &Keyboard{
			context:    context,
			device:     C.InterceptionDevice(device),
			slot:       uint32(device),
			hardwareID: hardwareID,
		}, nil
	}

	C.interception_destroy_context(context)
	return nil, errors.New("Interception did not report a connected keyboard")
}

// Send writes exactly one keyboard stroke through interception_send.
func (k *Keyboard) Send(code, state uint16, information uint32) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.context == nil {
		return false, errors.New("Interception keyboard context is closed")
	}
	written := C.send_key(
		k.context,
		k.device,
		C.ushort(code),
		C.ushort(state),
		C.uint(information),
	)
	return written == 1, nil
}

func (k *Keyboard) Slot() uint32 {
	return k.slot
}

func (k *Keyboard) HardwareID() string {
	return k.hardwareID
}

// Close releases every device and event handle owned by the upstream context.
// It is safe to call more than once.
func (k *Keyboard) Close() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.context != nil {
		C.interception_destroy_context(k.context)
		k.context = nil
	}
	return nil
}
