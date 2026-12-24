//go:build windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type virtualHIDKeyboardBackend struct {
	dll        *windows.DLL
	openProc   *windows.Proc
	submitProc *windows.Proc
	closeProc  *windows.Proc
	session    uintptr
	closed     bool
}

func virtualHIDError(buffer []byte, operation string, callErr error) error {
	message := strings.TrimRight(string(buffer), "\x00")
	if message != "" {
		return fmt.Errorf("%s: %s", operation, message)
	}
	if callErr != nil && callErr != syscall.Errno(0) {
		return fmt.Errorf("%s: %w", operation, callErr)
	}
	return fmt.Errorf("%s failed without an error message", operation)
}

func newVirtualHIDKeyboardBackend(dllPath string) (*virtualHIDKeyboardBackend, error) {
	dll, err := windows.LoadDLL(dllPath)
	if err != nil {
		return nil, fmt.Errorf("load libvirtualhid bridge %s: %w", dllPath, err)
	}

	backend := &virtualHIDKeyboardBackend{dll: dll}
	fail := func(err error) (*virtualHIDKeyboardBackend, error) {
		_ = dll.Release()
		return nil, err
	}
	if backend.openProc, err = dll.FindProc("vtt_vhid_open"); err != nil {
		return fail(fmt.Errorf("find vtt_vhid_open: %w", err))
	}
	if backend.submitProc, err = dll.FindProc("vtt_vhid_submit"); err != nil {
		return fail(fmt.Errorf("find vtt_vhid_submit: %w", err))
	}
	if backend.closeProc, err = dll.FindProc("vtt_vhid_close"); err != nil {
		return fail(fmt.Errorf("find vtt_vhid_close: %w", err))
	}

	errorBuffer := make([]byte, 2048)
	result, _, callErr := backend.openProc.Call(
		uintptr(unsafe.Pointer(&backend.session)),
		uintptr(unsafe.Pointer(&errorBuffer[0])),
		uintptr(len(errorBuffer)),
	)
	runtime.KeepAlive(&backend.session)
	runtime.KeepAlive(errorBuffer)
	if result == 0 {
		return fail(virtualHIDError(errorBuffer, "initialize libvirtualhid keyboard", callErr))
	}
	if backend.session == 0 {
		return fail(errors.New("libvirtualhid reported success without returning a keyboard session"))
	}
	return backend, nil
}

func (b *virtualHIDKeyboardBackend) SendKey(scanCode uint16, pressed bool) error {
	if b == nil || b.closed || b.session == 0 || b.submitProc == nil {
		return errors.New("libvirtualhid keyboard is not open")
	}
	if !virtualHIDSupportsScanCode(scanCode) {
		return fmt.Errorf("scan code 0x%04X has no HID usage in the pinned libvirtualhid Windows backend", scanCode)
	}

	errorBuffer := make([]byte, 2048)
	state := uintptr(0)
	if pressed {
		state = 1
	}
	result, _, callErr := b.submitProc.Call(
		b.session,
		uintptr(scanCode),
		state,
		uintptr(unsafe.Pointer(&errorBuffer[0])),
		uintptr(len(errorBuffer)),
	)
	runtime.KeepAlive(errorBuffer)
	if result == 0 {
		return virtualHIDError(errorBuffer, fmt.Sprintf("submit HID scan code 0x%04X", scanCode), callErr)
	}
	return nil
}

func (b *virtualHIDKeyboardBackend) Close() error {
	if b == nil || b.closed {
		return nil
	}
	b.closed = true

	var resultErr error
	if b.session != 0 && b.closeProc != nil {
		errorBuffer := make([]byte, 2048)
		result, _, callErr := b.closeProc.Call(
			b.session,
			uintptr(unsafe.Pointer(&errorBuffer[0])),
			uintptr(len(errorBuffer)),
		)
		runtime.KeepAlive(errorBuffer)
		if result == 0 {
			resultErr = virtualHIDError(errorBuffer, "close libvirtualhid keyboard", callErr)
		}
		b.session = 0
	}
	if b.dll != nil {
		resultErr = errors.Join(resultErr, b.dll.Release())
		b.dll = nil
	}
	return resultErr
}

func (p *windowsPlatform) VirtualHIDActive() bool {
	p.outputMu.Lock()
	defer p.outputMu.Unlock()
	return p.virtualHIDEnabled && p.virtualHIDBackend != nil
}

// SetVirtualHID selects a strict HID-only text output mode. The selection is
// retained on initialization failure so TypeText cannot silently fall back.
func (p *windowsPlatform) SetVirtualHID(enabled bool) error {
	p.outputMu.Lock()
	defer p.outputMu.Unlock()

	if !enabled {
		p.virtualHIDEnabled = false
		if p.virtualHIDBackend == nil {
			return nil
		}
		err := p.virtualHIDBackend.Close()
		p.virtualHIDBackend = nil
		return err
	}

	p.virtualHIDEnabled = true
	if err := extractVirtualHIDLicenseNotices(p.service.dataDir); err != nil {
		return err
	}
	if p.virtualHIDBackend != nil {
		return nil
	}

	dllPath, err := p.findVirtualHIDBridgeDLL()
	if err != nil {
		return err
	}
	backend, err := newVirtualHIDKeyboardBackend(dllPath)
	if err != nil {
		return err
	}
	p.virtualHIDBackend = backend
	return nil
}

func (p *windowsPlatform) findVirtualHIDBridgeDLL() (string, error) {
	dllPath := filepath.Join(p.service.dataDir, "runtime", "libvirtualhid-bridge.dll")
	if err := os.MkdirAll(filepath.Dir(dllPath), 0o700); err != nil {
		return "", fmt.Errorf("create Virtual HID runtime directory: %w", err)
	}

	if existing, err := os.ReadFile(dllPath); err == nil && bytes.Equal(existing, bundledVirtualHIDBridge) {
		return filepath.Abs(dllPath)
	}

	tempPath := dllPath + ".tmp"
	if err := os.WriteFile(tempPath, bundledVirtualHIDBridge, 0o600); err != nil {
		return "", fmt.Errorf("extract bundled libvirtualhid bridge: %w", err)
	}
	if err := os.Rename(tempPath, dllPath); err != nil {
		_ = os.Remove(dllPath)
		if retryErr := os.Rename(tempPath, dllPath); retryErr != nil {
			_ = os.Remove(tempPath)
			return "", fmt.Errorf("install bundled libvirtualhid bridge: %w", errors.Join(err, retryErr))
		}
	}
	return filepath.Abs(dllPath)
}


// extractVirtualHIDLicenseNotices writes the MIT notices for the embedded
// libvirtualhid client and its MIT-licensed dependencies next to the user's
// application data. This keeps the notices available with public app builds.
func extractVirtualHIDLicenseNotices(dataDir string) error {
	const embeddedDirectory = "resources/licenses"
	const outputDirectory = "licenses/libvirtualhid"
	files := []string{
		"libvirtualhid-MIT.txt",
		"HIDMaestro-MIT.txt",
		"lizardbyte-common-MIT.txt",
	}

	destinationDir := filepath.Join(dataDir, outputDirectory)
	if err := os.MkdirAll(destinationDir, 0o700); err != nil {
		return fmt.Errorf("create Virtual HID license directory: %w", err)
	}

	for _, name := range files {
		source := filepath.ToSlash(filepath.Join(embeddedDirectory, name))
		content, err := virtualHIDLicenseNotices.ReadFile(source)
		if err != nil {
			return fmt.Errorf("read embedded license notice %s: %w", name, err)
		}

		destination := filepath.Join(destinationDir, name)
		if existing, readErr := os.ReadFile(destination); readErr == nil && bytes.Equal(existing, content) {
			continue
		}

		temporary := destination + ".tmp"
		if err := os.WriteFile(temporary, content, 0o600); err != nil {
			return fmt.Errorf("write Virtual HID license notice %s: %w", name, err)
		}
		if err := os.Rename(temporary, destination); err != nil {
			_ = os.Remove(destination)
			if retryErr := os.Rename(temporary, destination); retryErr != nil {
				_ = os.Remove(temporary)
				return fmt.Errorf("install Virtual HID license notice %s: %w", name, errors.Join(err, retryErr))
			}
		}
	}
	return nil
}

// virtualHIDSupportsScanCode mirrors the supported scan-code set in the
// pinned libvirtualhid Windows backend. This prevents its per-key Win32
// fallback from ever receiving a scan code through this Go bridge.
func virtualHIDSupportsScanCode(scanCode uint16) bool {
	code := uint8(scanCode)
	prefix := scanCode & 0xFF00

	if prefix == 0xE000 || prefix == 0xE100 {
		switch code {
		case 0x1D, 0x1C, 0x20, 0x2E, 0x30, 0x35, 0x37, 0x38, 0x45, 0x46,
			0x47, 0x48, 0x49, 0x4B, 0x4D, 0x4F, 0x50, 0x51,
			0x52, 0x53, 0x5B, 0x5C, 0x5D, 0x5E:
			return true
		default:
			return false
		}
	}

	switch code {
	case 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09,
		0x0A, 0x0B, 0x0C, 0x0D, 0x0E, 0x0F, 0x10, 0x11, 0x12,
		0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1A, 0x1B,
		0x1C, 0x1D, 0x1E, 0x1F, 0x20, 0x21, 0x22, 0x23, 0x24,
		0x25, 0x26, 0x27, 0x28, 0x29, 0x2A, 0x2B, 0x2C, 0x2D,
		0x2E, 0x2F, 0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36,
		0x37, 0x38, 0x39, 0x3A, 0x45, 0x46, 0x56, 0x57, 0x58:
		return true
	}
	if code >= 0x3B && code <= 0x44 {
		return true
	}
	if code >= 0x47 && code <= 0x53 {
		return true
	}
	if code >= 0x64 && code <= 0x6F {
		return true
	}
	return false
}

func sendVirtualHIDText(backend *virtualHIDKeyboardBackend, text string, delay time.Duration) error {
	for _, character := range text {
		strokes, err := interceptionStrokesForRune(character)
		if err != nil {
			return fmt.Errorf("Virtual HID cannot represent %q using the Hungarian keyboard mapping: %w", character, err)
		}
		for _, stroke := range strokes {
			if !virtualHIDSupportsScanCode(stroke) {
				return fmt.Errorf("Virtual HID does not support scan code 0x%04X for character %q", stroke, character)
			}
		}
		if err := sendVirtualHIDStrokes(backend, strokes, delay, delay); err != nil {
			return fmt.Errorf("Virtual HID character %q: %w", character, err)
		}
	}
	return nil
}

func sendVirtualHIDStrokes(backend *virtualHIDKeyboardBackend, strokes []uint16, delayAfterPress, delayAfterRelease time.Duration) error {
	if len(strokes) == 0 {
		return nil
	}

	pressed := make([]uint16, 0, len(strokes))
	for _, scanCode := range strokes {
		if err := backend.SendKey(scanCode, true); err != nil {
			var cleanupErr error
			for i := len(pressed) - 1; i >= 0; i-- {
				cleanupErr = errors.Join(cleanupErr, backend.SendKey(pressed[i], false))
			}
			return errors.Join(fmt.Errorf("HID key-down 0x%04X: %w", scanCode, err), cleanupErr)
		}
		pressed = append(pressed, scanCode)
	}

	if delayAfterPress > 0 {
		time.Sleep(delayAfterPress)
	}

	// HID reports represent the entire pressed-key state. Release the
	// character before its modifier so a Shift/AltGr chord remains modified
	// until the character key is up.
	var releaseErr error
	for i := len(strokes) - 1; i >= 0; i-- {
		releaseErr = errors.Join(releaseErr, backend.SendKey(strokes[i], false))
	}
	if releaseErr != nil {
		for i := len(strokes) - 1; i >= 0; i-- {
			releaseErr = errors.Join(releaseErr, backend.SendKey(strokes[i], false))
		}
	}

	if delayAfterPress > 0 {
		time.Sleep(delayAfterPress)
	}
	if delayAfterRelease > 0 {
		time.Sleep(delayAfterRelease)
	} else {
		waitInterceptionSync(time.Millisecond)
	}
	if releaseErr != nil {
		return fmt.Errorf("HID key-up failed: %w", releaseErr)
	}
	return nil
}
