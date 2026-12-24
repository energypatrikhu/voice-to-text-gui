//go:build windows

package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	windowListUser32      = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows       = windowListUser32.NewProc("EnumWindows")
	procIsWindowVisible   = windowListUser32.NewProc("IsWindowVisible")
	procWindowTitleLength = windowListUser32.NewProc("GetWindowTextLengthW")
	procWindowTitle       = windowListUser32.NewProc("GetWindowTextW")
	procWindowProcessID   = windowListUser32.NewProc("GetWindowThreadProcessId")
	windowListKernel32    = windows.NewLazySystemDLL("kernel32.dll")
	procWindowCurrentPID  = windowListKernel32.NewProc("GetCurrentProcessId")
)

func processExecutablePath(pid uint32) string {
	if pid == 0 {
		return ""
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(process)

	buffer := make([]uint16, 32768)
	size := uint32(len(buffer))
	if err := windows.QueryFullProcessImageName(process, 0, &buffer[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buffer[:size])
}

func activeWindowExecutablePath() string {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return ""
	}
	var pid uint32
	procGetWindowProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return processExecutablePath(pid)
}

func (p *windowsPlatform) ListAvailableWindows() ([]AvailableWindow, error) {
	windowsFound := make([]AvailableWindow, 0, 32)
	seenExecutables := make(map[string]bool)
	currentPID, _, _ := procWindowCurrentPID.Call()

	callback := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		visible, _, _ := procIsWindowVisible.Call(hwnd)
		if visible == 0 {
			return 1
		}
		titleLength, _, _ := procWindowTitleLength.Call(hwnd)
		if titleLength == 0 || titleLength > 32767 {
			return 1
		}
		titleBuffer := make([]uint16, int(titleLength)+1)
		read, _, _ := procWindowTitle.Call(
			hwnd,
			uintptr(unsafe.Pointer(&titleBuffer[0])),
			uintptr(len(titleBuffer)),
		)
		title := strings.TrimSpace(windows.UTF16ToString(titleBuffer[:read]))
		if title == "" {
			return 1
		}

		var pid uint32
		procWindowProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 || uintptr(pid) == currentPID {
			return 1
		}
		executablePath := processExecutablePath(pid)
		if executablePath == "" {
			return 1
		}
		key := strings.ToLower(filepath.Clean(executablePath))
		if seenExecutables[key] {
			return 1
		}
		seenExecutables[key] = true
		windowsFound = append(windowsFound, AvailableWindow{
			Title:          title,
			Executable:     filepath.Base(executablePath),
			ExecutablePath: executablePath,
		})
		return 1
	})

	result, _, callErr := procEnumWindows.Call(callback, 0)
	runtime.KeepAlive(callback)
	if result == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return nil, fmt.Errorf("enumerate visible windows: %w", callErr)
		}
		return nil, fmt.Errorf("EnumWindows failed")
	}

	sort.Slice(windowsFound, func(i, j int) bool {
		left := strings.ToLower(windowsFound[i].Executable)
		right := strings.ToLower(windowsFound[j].Executable)
		if left == right {
			return strings.ToLower(windowsFound[i].Title) < strings.ToLower(windowsFound[j].Title)
		}
		return left < right
	})
	return windowsFound, nil
}
