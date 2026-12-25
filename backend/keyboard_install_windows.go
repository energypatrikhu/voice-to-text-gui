//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         windows.Handle
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     windows.Handle
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    windows.Handle
	dwHotKey     uint32
	hIcon        windows.Handle
	hProcess     windows.Handle
}

var shellExecuteExProc = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

func (p *windowsPlatform) InstallKeyboardBackendDriver(backend string) error {
	switch backend {
	case "interception":
		return p.installInterceptionDriver()
	default:
		return fmt.Errorf("driver installation is not supported for keyboard backend %q", backend)
	}
}

func (p *windowsPlatform) installInterceptionDriver() error {
	version := strings.TrimSpace(bundledInterceptionVersion)
	if len(bundledInterceptionInstaller) == 0 {
		return fmt.Errorf("the Interception %s driver installer is not embedded; run scripts/prepare-interception-runtime.ps1 and rebuild the application", version)
	}

	tempDir, err := os.MkdirTemp(p.service.dataDir, "interception-driver-*")
	if err != nil {
		return fmt.Errorf("create temporary Interception installer directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	installerPath := filepath.Join(tempDir, "install-interception.exe")
	if err := os.WriteFile(installerPath, bundledInterceptionInstaller, 0o700); err != nil {
		return fmt.Errorf("extract Interception %s installer: %w", version, err)
	}

	exitCode, err := runElevatedInstaller(installerPath, "/install", tempDir)
	if err != nil {
		return fmt.Errorf("Interception %s driver installation was not completed: %w", version, err)
	}
	if !p.interceptionDriverInstalled() {
		return fmt.Errorf("the installer exited, but keyboard.sys and mouse.sys were not found in the Windows drivers directory")
	}

	p.service.log("Interception "+version+" driver installer completed. Restart Windows if the installer requests it.", "Info", false)
	if exitCode == 3010 {
		p.service.log("Windows requires a restart to complete Interception installation.", "Warning", false)
	}
	if normalizeKeyboardBackend(nestedMap(p.service.configSnapshot(), "others")["keyboardBackend"]) == "interception" {
		if err := p.SetKeyboardBackend("interception"); err != nil {
			p.service.log("Interception driver is installed, but the keyboard backend is not ready yet: "+err.Error(), "Warning", false)
		}
	}
	return nil
}

func runElevatedInstaller(executable, arguments, workingDirectory string) (uint32, error) {
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return 0, err
	}
	file, err := windows.UTF16PtrFromString(executable)
	if err != nil {
		return 0, err
	}
	params, err := windows.UTF16PtrFromString(arguments)
	if err != nil {
		return 0, err
	}
	directory, err := windows.UTF16PtrFromString(workingDirectory)
	if err != nil {
		return 0, err
	}

	info := shellExecuteInfo{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfo{})),
		fMask:        0x00000040, // SEE_MASK_NOCLOSEPROCESS
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: params,
		lpDirectory:  directory,
		nShow:        1, // SW_SHOWNORMAL: keep the installer's UI visible
	}

	result, _, callErr := shellExecuteExProc.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(verb)
	runtime.KeepAlive(file)
	runtime.KeepAlive(params)
	runtime.KeepAlive(directory)
	runtime.KeepAlive(&info)
	if result == 0 {
		if callErr != nil && callErr != windows.ERROR_SUCCESS {
			return 0, fmt.Errorf("request administrator permission to run %s: %w", filepath.Base(executable), callErr)
		}
		return 0, fmt.Errorf("Windows could not start the elevated installer")
	}
	if info.hProcess == 0 {
		return 0, fmt.Errorf("Windows started %s without returning an installer process handle", filepath.Base(executable))
	}
	defer windows.CloseHandle(info.hProcess)

	waitResult, err := windows.WaitForSingleObject(info.hProcess, windows.INFINITE)
	if err != nil {
		return 0, fmt.Errorf("wait for %s: %w", filepath.Base(executable), err)
	}
	if waitResult != windows.WAIT_OBJECT_0 {
		return 0, fmt.Errorf("unexpected wait result 0x%X from %s", waitResult, filepath.Base(executable))
	}

	var exitCode uint32
	if err := windows.GetExitCodeProcess(info.hProcess, &exitCode); err != nil {
		return 0, fmt.Errorf("read %s exit code: %w", filepath.Base(executable), err)
	}
	if exitCode != 0 && exitCode != 3010 {
		return exitCode, fmt.Errorf("%s exited with code %d", filepath.Base(executable), exitCode)
	}
	return exitCode, nil
}
