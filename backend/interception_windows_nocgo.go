//go:build windows && !cgo

package main

import (
	"fmt"
	"time"
)

const modifierReleaseTimeout = 3 * time.Second

type interceptionKeyboardBackend struct{}

func newInterceptionKeyboardBackend() (*interceptionKeyboardBackend, error) {
	return nil, fmt.Errorf("Interception requires CGO_ENABLED=1 and the Visual Studio C++ Build Tools Clang toolchain")
}

func (*interceptionKeyboardBackend) write(keyboardInputData) (bool, error) {
	return false, fmt.Errorf("Interception requires cgo")
}

func (*interceptionKeyboardBackend) typer(time.Duration, time.Duration) (*interceptionTyper, error) {
	return nil, fmt.Errorf("Interception requires CGO_ENABLED=1 and the Visual Studio C++ Build Tools Clang toolchain")
}

func (*interceptionKeyboardBackend) DeviceSlot() uint32 { return 0 }
func (*interceptionKeyboardBackend) DeviceHardwareID() string { return "" }
func (*interceptionKeyboardBackend) Close() error { return nil }
