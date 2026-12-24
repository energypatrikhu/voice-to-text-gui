//go:build windows

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	libVirtualHIDDriverURL  = "https://github.com/LizardByte/libvirtualhid/releases/download/v2026.1224.1439.56/libvirtualhid-Windows-AMD64-driver-installer.msi"
	libVirtualHIDDriverSHA  = "8d76dd562e7bbdd83dc3c7fc09d3a489209d5c16050de3ab55f9a3887cd2a40f"
	libVirtualHIDDriverSize = int64(3186688)

	interceptionReleaseURL  = "https://github.com/oblitum/Interception/releases/download/v1.0.1/Interception.zip"
	interceptionReleaseSize = int64(389119)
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
	case "virtualhid":
		return p.installVirtualHIDDriver()
	case "interception":
		return p.installInterceptionDriver()
	default:
		return fmt.Errorf("driver installation is not supported for keyboard backend %q", backend)
	}
}

func (p *windowsPlatform) installVirtualHIDDriver() error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	packageBytes, err := downloadInstallerAsset(ctx, libVirtualHIDDriverURL, libVirtualHIDDriverSize, 16<<20)
	if err != nil {
		return fmt.Errorf("download libvirtualhid Windows driver: %w", err)
	}
	digest := sha256.Sum256(packageBytes)
	actualSHA := hex.EncodeToString(digest[:])
	if actualSHA != libVirtualHIDDriverSHA {
		return fmt.Errorf("libvirtualhid driver package SHA-256 mismatch (expected %s, got %s)", libVirtualHIDDriverSHA, actualSHA)
	}

	tempDir, err := os.MkdirTemp(p.service.dataDir, "libvirtualhid-driver-*")
	if err != nil {
		return fmt.Errorf("create temporary libvirtualhid installer directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	msiPath := filepath.Join(tempDir, "libvirtualhid-driver.msi")
	if err := os.WriteFile(msiPath, packageBytes, 0o600); err != nil {
		return fmt.Errorf("save libvirtualhid driver installer: %w", err)
	}

	arguments := "/i \"" + strings.ReplaceAll(msiPath, "\"", "\"\"") + "\""
	systemRoot := os.Getenv("SystemRoot")
	if systemRoot == "" {
		systemRoot = `C:\Windows`
	}
	msiexecPath := filepath.Join(systemRoot, "System32", "msiexec.exe")
	if _, err := os.Stat(msiexecPath); err != nil {
		return fmt.Errorf("Windows Installer was not found at %s: %w", msiexecPath, err)
	}
	exitCode, err := runElevatedInstaller(msiexecPath, arguments, tempDir)
	if err != nil {
		return fmt.Errorf("libvirtualhid driver installation was not completed: %w", err)
	}
	if !p.virtualHIDDriverInstalled() {
		return fmt.Errorf("the MSI completed, but the libvirtualhid_broker service was not registered")
	}

	p.service.log("libvirtualhid Windows driver installer completed", "Info", false)
	if exitCode == 3010 {
		p.service.log("Windows requires a restart to complete libvirtualhid installation.", "Warning", false)
	}
	if normalizeKeyboardBackend(nestedMap(p.service.configSnapshot(), "others")["keyboardBackend"]) == "virtualhid" {
		if err := p.SetKeyboardBackend("virtualhid"); err != nil {
			// The driver may be installed successfully while its separate
			// machine-license activation is still pending.
			p.service.log("libvirtualhid driver is installed, but the keyboard is not ready yet: "+err.Error(), "Warning", false)
		}
	}
	return nil
}

func (p *windowsPlatform) installInterceptionDriver() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	archiveBytes, err := downloadInstallerAsset(ctx, interceptionReleaseURL, interceptionReleaseSize, 2<<20)
	if err != nil {
		return fmt.Errorf("download Interception release: %w", err)
	}

	installerBytes, err := findInterceptionInstaller(archiveBytes)
	if err != nil {
		return err
	}

	tempDir, err := os.MkdirTemp(p.service.dataDir, "interception-driver-*")
	if err != nil {
		return fmt.Errorf("create temporary Interception installer directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	installerPath := filepath.Join(tempDir, "install-interception.exe")
	if err := os.WriteFile(installerPath, installerBytes, 0o700); err != nil {
		return fmt.Errorf("extract Interception installer: %w", err)
	}

	exitCode, err := runElevatedInstaller(installerPath, "/install", tempDir)
	if err != nil {
		return fmt.Errorf("Interception driver installation was not completed: %w", err)
	}
	if !p.interceptionDriverInstalled() {
		return fmt.Errorf("the installer exited, but keyboard.sys and mouse.sys were not found in the Windows drivers directory")
	}

	p.service.log("Interception driver installer completed. Restart Windows if the installer requests it.", "Info", false)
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

func downloadInstallerAsset(ctx context.Context, assetURL string, expectedSize, maximumSize int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create download request: %w", err)
	}
	request.Header.Set("User-Agent", "Voice-To-Text-GUI")
	request.Header.Set("Accept", "application/octet-stream")

	client := &http.Client{Timeout: 4 * time.Minute}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("request upstream installer: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream returned HTTP %s", response.Status)
	}
	if response.ContentLength > maximumSize {
		return nil, fmt.Errorf("installer asset exceeds the %d-byte safety limit", maximumSize)
	}
	if expectedSize > 0 && response.ContentLength >= 0 && response.ContentLength != expectedSize {
		return nil, fmt.Errorf("upstream asset size changed (expected %d bytes, received %d)", expectedSize, response.ContentLength)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, maximumSize+1))
	if err != nil {
		return nil, fmt.Errorf("read upstream installer: %w", err)
	}
	if int64(len(data)) > maximumSize {
		return nil, fmt.Errorf("installer asset exceeds the %d-byte safety limit", maximumSize)
	}
	if expectedSize > 0 && int64(len(data)) != expectedSize {
		return nil, fmt.Errorf("upstream asset size changed (expected %d bytes, received %d)", expectedSize, len(data))
	}
	return data, nil
}

func findInterceptionInstaller(archiveBytes []byte) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		return nil, fmt.Errorf("open official Interception release archive: %w", err)
	}

	const expectedPath = "command line installer/install-interception.exe"
	for _, entry := range reader.File {
		name := strings.TrimPrefix(path.Clean(strings.ReplaceAll(entry.Name, "\\", "/")), "./")
		if !strings.EqualFold(name, expectedPath) {
			continue
		}
		if entry.FileInfo().IsDir() || entry.UncompressedSize64 == 0 || entry.UncompressedSize64 > 8<<20 {
			return nil, fmt.Errorf("the Interception release contains an invalid installer entry")
		}
		file, err := entry.Open()
		if err != nil {
			return nil, fmt.Errorf("open Interception installer in release archive: %w", err)
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, 8<<20+1))
		if err != nil {
			return nil, fmt.Errorf("read Interception installer: %w", err)
		}
		if len(data) == 0 || len(data) > 8<<20 {
			return nil, fmt.Errorf("the Interception installer has an invalid size")
		}
		return data, nil
	}
	return nil, fmt.Errorf("official Interception release did not contain %q", expectedPath)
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
