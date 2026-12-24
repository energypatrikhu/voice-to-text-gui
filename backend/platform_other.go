//go:build !windows

package main

import (
	"errors"
	"time"
)

type unsupportedPlatform struct{}

func newPlatformRuntime(*DesktopService) platformRuntime { return unsupportedPlatform{} }
func (unsupportedPlatform) Start() error { return errors.New("native audio and global hooks are currently implemented for Windows only") }
func (unsupportedPlatform) Close() {}
func (unsupportedPlatform) Speak(string) error { return errors.New("speech synthesis is not available on this platform yet") }
func (unsupportedPlatform) TypeText(string,time.Duration) error { return errors.New("text injection is not available on this platform yet") }
func (unsupportedPlatform) SendKey(string) error { return errors.New("key injection is not available on this platform yet") }
func (unsupportedPlatform) ActiveWindowName() string { return "" }

func (unsupportedPlatform) InterceptionDriverInstalled() bool { return false }
func (unsupportedPlatform) InterceptionActive() bool { return false }
func (unsupportedPlatform) VirtualHIDActive() bool { return false }
func (unsupportedPlatform) RefreshSpeechModels() {}

func (unsupportedPlatform) SetInterception(bool) error {
	return errors.New("Interception is only supported on Windows")
}

func (unsupportedPlatform) SetVirtualHID(bool) error {
	return errors.New("Virtual HID is only supported on Windows")
}
