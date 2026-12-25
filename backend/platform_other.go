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
func (unsupportedPlatform) TypeText(string) error { return errors.New("text injection is not available on this platform yet") }
func (unsupportedPlatform) SendKey(string) error { return errors.New("key injection is not available on this platform yet") }
func (unsupportedPlatform) ActiveWindowName() string { return "" }
func (unsupportedPlatform) SetShortcutRecording(bool) {}
func (unsupportedPlatform) ListAvailableWindows() ([]AvailableWindow, error) {
	return nil, errors.New("window enumeration is only supported on Windows")
}

func (unsupportedPlatform) KeyboardBackendStatus() KeyboardBackendStatus {
	return KeyboardBackendStatus{}
}

func (unsupportedPlatform) SpeechEngineStatus() SpeechEngineStatus {
	return SpeechEngineStatus{RecognitionEngine: "whisper.cpp", SynthesisEngine: "Piper", RecognitionBackend: "Unavailable"}
}

func (unsupportedPlatform) SetKeyboardBackend(string) error {
	return errors.New("keyboard output backends are only supported on Windows")
}

func (unsupportedPlatform) InstallKeyboardBackendDriver(string) error {
	return errors.New("keyboard driver installation is only supported on Windows")
}


func (unsupportedPlatform) RefreshSpeechModels() {}
