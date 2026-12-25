//go:build windows

package main

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"golang.org/x/sys/windows"
)

const (
	updateHelperModeEnv   = "VTT_UPDATE_HELPER"
	updateHelperTargetEnv = "VTT_UPDATE_TARGET"
	updateHelperSourceEnv = "VTT_UPDATE_SOURCE"
	updateHelperTempEnv   = "VTT_UPDATE_TEMP_DIR"
	updateHelperReadyEnv  = "VTT_UPDATE_READY"
	updateHelperPIDEnv    = "VTT_UPDATE_PARENT_PID"
	updateHelperAlgoEnv   = "VTT_UPDATE_DIGEST_ALGO"
	updateHelperHashEnv   = "VTT_UPDATE_DIGEST"
	updateCleanupOldEnv   = "VTT_UPDATE_CLEANUP_OLD"

	updateHelperReadyTimeout = 30 * time.Second
	updateParentExitTimeout  = 2 * time.Minute
)

func stageAndStartUpdateHelper(
	ctx context.Context,
	provider updater.Provider,
	release *updater.Release,
	progress func(written, total int64),
) error {
	if provider == nil || release == nil {
		return errors.New("update provider or release is unavailable")
	}
	if !strings.EqualFold(filepath.Base(release.Artifact.Filename), "voice-to-text.exe") {
		return fmt.Errorf("unexpected update artifact %q", release.Artifact.Filename)
	}

	verification := release.Verification
	if verification == nil || len(verification.Digest) == 0 {
		return errors.New("the release does not provide a checksum")
	}
	if len(verification.Signature) > 0 {
		return errors.New("the release uses a signature, but no public signing key is configured")
	}

	algo := strings.ToLower(strings.TrimSpace(verification.DigestAlgo))
	if algo == "" {
		algo = "sha256"
	}
	hasher, err := updateDigestHasher(algo)
	if err != nil {
		return err
	}

	tempRoot := strings.TrimSpace(os.Getenv("TEMP"))
	if tempRoot == "" {
		tempRoot = os.TempDir()
	}
	tempRoot, err = filepath.Abs(tempRoot)
	if err != nil {
		return fmt.Errorf("resolve TEMP directory: %w", err)
	}
	if info, err := os.Stat(tempRoot); err != nil || !info.IsDir() {
		return fmt.Errorf("TEMP directory is unavailable: %s", tempRoot)
	}

	stagingDir, err := os.MkdirTemp(tempRoot, "voice-to-text-update-*")
	if err != nil {
		return fmt.Errorf("create update directory in TEMP: %w", err)
	}
	handedOff := false
	defer func() {
		if !handedOff {
			_ = os.RemoveAll(stagingDir)
		}
	}()

	artifactPath := filepath.Join(stagingDir, "voice-to-text.exe")
	artifact, err := os.OpenFile(artifactPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return fmt.Errorf("create update artifact in TEMP: %w", err)
	}

	downloadErr := provider.Download(ctx, release, io.MultiWriter(artifact, hasher), func(written, total int64) {
		if progress != nil {
			progress(written, total)
		}
	})
	if downloadErr != nil {
		_ = artifact.Close()
		return fmt.Errorf("download update: %w", downloadErr)
	}
	if err := artifact.Sync(); err != nil {
		_ = artifact.Close()
		return fmt.Errorf("flush downloaded update: %w", err)
	}
	if err := artifact.Close(); err != nil {
		return fmt.Errorf("close downloaded update: %w", err)
	}

	info, err := os.Stat(artifactPath)
	if err != nil {
		return fmt.Errorf("inspect downloaded update: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("downloaded update is empty or is not a regular file")
	}
	if release.Artifact.Size > 0 && info.Size() != release.Artifact.Size {
		return fmt.Errorf("downloaded update size mismatch: got %d bytes, expected %d", info.Size(), release.Artifact.Size)
	}
	if subtle.ConstantTimeCompare(hasher.Sum(nil), verification.Digest) != 1 {
		return errors.New("downloaded update checksum verification failed")
	}

	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve installed application: %w", err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return fmt.Errorf("resolve installed application path: %w", err)
	}

	if err := startUpdateSwapHelper(stagingDir, artifactPath, executable, algo, hex.EncodeToString(verification.Digest)); err != nil {
		return err
	}

	// The helper now owns the TEMP directory and removes it on every exit path.
	handedOff = true
	return nil
}

func updateDigestHasher(algo string) (hash.Hash, error) {
	switch algo {
	case "sha256":
		return sha256.New(), nil
	case "sha512":
		return sha512.New(), nil
	default:
		return nil, fmt.Errorf("unsupported release digest algorithm %q", algo)
	}
}

func startUpdateSwapHelper(stagingDir, artifactPath, executable, algo, digest string) error {
	readyPath := filepath.Join(stagingDir, ".helper-ready")
	cmd := exec.Command(executable)
	cmd.Dir = filepath.Dir(executable)
	cmd.Env = append(os.Environ(),
		updateHelperModeEnv+"=1",
		updateHelperTargetEnv+"="+executable,
		updateHelperSourceEnv+"="+artifactPath,
		updateHelperTempEnv+"="+stagingDir,
		updateHelperReadyEnv+"="+readyPath,
		updateHelperPIDEnv+"="+strconv.Itoa(os.Getpid()),
		updateHelperAlgoEnv+"="+algo,
		updateHelperHashEnv+"="+digest,
	)
	setDetachedUpdateProcess(cmd)

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start update helper: %w", err)
	}

	deadline := time.Now().Add(updateHelperReadyTimeout)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(readyPath)
		if err == nil {
			status := strings.TrimSpace(string(data))
			if status == "ready" {
				_ = cmd.Process.Release()
				return nil
			}
			if strings.HasPrefix(status, "error:") {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
				return fmt.Errorf("update helper initialization failed: %s", strings.TrimSpace(strings.TrimPrefix(status, "error:")))
			}
		} else if !os.IsNotExist(err) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return fmt.Errorf("read update helper status: %w", err)
		}
		time.Sleep(25 * time.Millisecond)
	}

	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return errors.New("update helper did not become ready")
}

func setDetachedUpdateProcess(cmd *exec.Cmd) {
	const (
		detachedProcess        = 0x00000008
		createNoWindow         = 0x08000000
		createNewProcessGroup  = 0x00000200
		createBreakawayFromJob = 0x01000000
	)

	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: detachedProcess | createNoWindow | createNewProcessGroup | createBreakawayFromJob,
		HideWindow:    true,
	}

	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	err := windows.QueryInformationJobObject(
		0,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
		nil,
	)
	const needsBreakaway = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE |
		windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK |
		windows.JOB_OBJECT_LIMIT_SILENT_BREAKAWAY_OK
	if err == nil && info.BasicLimitInformation.LimitFlags&needsBreakaway == 0 {
		cmd.SysProcAttr.CreationFlags &^= createBreakawayFromJob
	}
}

func runUpdateHelperMode() bool {
	if os.Getenv(updateHelperModeEnv) != "1" {
		return false
	}
	os.Exit(runUpdateSwapHelper())
	return true
}

func runUpdateSwapHelper() int {
	target := filepath.Clean(os.Getenv(updateHelperTargetEnv))
	source := filepath.Clean(os.Getenv(updateHelperSourceEnv))
	tempDir := filepath.Clean(os.Getenv(updateHelperTempEnv))
	readyPath := filepath.Clean(os.Getenv(updateHelperReadyEnv))
	parentPID, _ := strconv.Atoi(os.Getenv(updateHelperPIDEnv))
	algo := strings.ToLower(strings.TrimSpace(os.Getenv(updateHelperAlgoEnv)))
	expectedDigest, decodeErr := hex.DecodeString(os.Getenv(updateHelperHashEnv))

	failBeforeHandoff := func(err error) int {
		if readyPath != "." && readyPath != "" {
			_ = os.WriteFile(readyPath, []byte("error:"+err.Error()), 0o600)
		}
		if tempDir != "." && tempDir != "" {
			_ = os.RemoveAll(tempDir)
		}
		return 1
	}

	if target == "" || target == "." || source == "" || source == "." || tempDir == "" || tempDir == "." || readyPath == "" || readyPath == "." {
		return failBeforeHandoff(errors.New("missing update helper paths"))
	}
	if parentPID <= 0 {
		return failBeforeHandoff(errors.New("invalid parent process ID"))
	}
	if decodeErr != nil || len(expectedDigest) == 0 {
		return failBeforeHandoff(errors.New("invalid update checksum"))
	}

	executable, err := os.Executable()
	if err != nil {
		return failBeforeHandoff(err)
	}
	if !strings.EqualFold(filepath.Clean(executable), target) {
		return failBeforeHandoff(errors.New("update target does not match the helper executable"))
	}
	relativeSource, err := filepath.Rel(tempDir, source)
	if err != nil || relativeSource == "." || relativeSource == ".." ||
		strings.HasPrefix(relativeSource, ".."+string(os.PathSeparator)) || filepath.IsAbs(relativeSource) {
		return failBeforeHandoff(errors.New("update artifact is outside its TEMP staging directory"))
	}
	relativeReady, err := filepath.Rel(tempDir, readyPath)
	if err != nil || relativeReady == ".." ||
		strings.HasPrefix(relativeReady, ".."+string(os.PathSeparator)) || filepath.IsAbs(relativeReady) {
		return failBeforeHandoff(errors.New("helper readiness file is outside its TEMP staging directory"))
	}
	sourceInfo, err := os.Lstat(source)
	if err != nil || !sourceInfo.Mode().IsRegular() || sourceInfo.Size() == 0 {
		return failBeforeHandoff(errors.New("staged update artifact is unavailable"))
	}

	if err := os.WriteFile(readyPath, []byte("ready"), 0o600); err != nil {
		return failBeforeHandoff(fmt.Errorf("signal helper readiness: %w", err))
	}
	defer os.RemoveAll(tempDir)

	if err := waitForUpdateParent(parentPID, updateParentExitTimeout); err != nil {
		return 1
	}

	if err := replaceRunningExecutable(target, source, algo, expectedDigest); err != nil {
		// The swap routine restores the original executable before returning.
		_ = launchUpdatedApplication(target, "")
		return 1
	}
	return 0
}

func waitForUpdateParent(pid int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !updateProcessIsAlive(pid) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("application process %d did not exit within %s", pid, timeout)
}

func updateProcessIsAlive(pid int) bool {
	const processQueryLimitedInformation = 0x1000
	const stillActive = 259

	handle, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(handle)

	var exitCode uint32
	if err := syscall.GetExitCodeProcess(handle, &exitCode); err != nil {
		return false
	}
	return exitCode == stillActive
}

func replaceRunningExecutable(target, source, algo string, expectedDigest []byte) error {
	newFile, err := os.CreateTemp(filepath.Dir(target), ".voice-to-text-update-*.exe")
	if err != nil {
		return fmt.Errorf("create same-volume replacement file: %w", err)
	}
	newPath := newFile.Name()
	if err := newFile.Close(); err != nil {
		_ = os.Remove(newPath)
		return fmt.Errorf("close replacement file: %w", err)
	}
	removeNewFile := true
	defer func() {
		if removeNewFile {
			_ = os.Remove(newPath)
		}
	}()

	if err := copyAndVerifyUpdate(source, newPath, algo, expectedDigest); err != nil {
		return err
	}

	aside := fmt.Sprintf("%s.old.%d", target, time.Now().UnixNano())
	if err := os.Rename(target, aside); err != nil {
		return fmt.Errorf("move current executable aside: %w", err)
	}
	if err := os.Rename(newPath, target); err != nil {
		if restoreErr := os.Rename(aside, target); restoreErr != nil {
			return fmt.Errorf("install update: %v; restore previous executable: %w", err, restoreErr)
		}
		return fmt.Errorf("install update: %w", err)
	}
	removeNewFile = false

	if err := launchUpdatedApplication(target, aside); err != nil {
		_ = os.Remove(target)
		if restoreErr := os.Rename(aside, target); restoreErr != nil {
			return fmt.Errorf("launch updated application: %v; restore previous executable: %w", err, restoreErr)
		}
		return fmt.Errorf("launch updated application: %w", err)
	}
	return nil
}

func copyAndVerifyUpdate(source, destination, algo string, expectedDigest []byte) error {
	hasher, err := updateDigestHasher(algo)
	if err != nil {
		return err
	}

	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open TEMP update artifact: %w", err)
	}
	defer input.Close()

	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return fmt.Errorf("open replacement file: %w", err)
	}
	copyErr := func() error {
		if _, err := io.Copy(io.MultiWriter(output, hasher), input); err != nil {
			return err
		}
		if err := output.Sync(); err != nil {
			return err
		}
		return output.Close()
	}()
	if copyErr != nil {
		_ = output.Close()
		_ = os.Remove(destination)
		return fmt.Errorf("copy update into application directory: %w", copyErr)
	}
	if subtle.ConstantTimeCompare(hasher.Sum(nil), expectedDigest) != 1 {
		_ = os.Remove(destination)
		return errors.New("update checksum changed while copying from TEMP")
	}
	return nil
}

func launchUpdatedApplication(path, cleanupOld string) error {
	cmd := exec.Command(path)
	cmd.Dir = filepath.Dir(path)
	cmd.Env = updateApplicationEnvironment(cleanupOld)
	setDetachedUpdateProcess(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

func updateApplicationEnvironment(cleanupOld string) []string {
	blocked := map[string]bool{
		updateHelperModeEnv: true,
		updateHelperTargetEnv: true,
		updateHelperSourceEnv: true,
		updateHelperTempEnv: true,
		updateHelperReadyEnv: true,
		updateHelperPIDEnv: true,
		updateHelperAlgoEnv: true,
		updateHelperHashEnv: true,
		updateCleanupOldEnv: true,
	}
	env := make([]string, 0, len(os.Environ())+1)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !blocked[strings.ToUpper(key)] {
			env = append(env, entry)
		}
	}
	if cleanupOld != "" {
		env = append(env, updateCleanupOldEnv+"="+cleanupOld)
	}
	return env
}

func cleanupPreviousUpdateArtifacts() {
	aside := strings.TrimSpace(os.Getenv(updateCleanupOldEnv))
	_ = os.Unsetenv(updateCleanupOldEnv)

	if aside != "" {
		executable, err := os.Executable()
		if err == nil {
			expectedPrefix := strings.ToLower(filepath.Base(executable) + ".old.")
			if strings.EqualFold(filepath.Dir(aside), filepath.Dir(executable)) &&
				strings.HasPrefix(strings.ToLower(filepath.Base(aside)), expectedPrefix) {
				go func() {
					for attempt := 0; attempt < 80; attempt++ {
						err := os.Remove(aside)
						if err == nil || os.IsNotExist(err) {
							return
						}
						time.Sleep(250 * time.Millisecond)
					}
				}()
			}
		}
	}

	cleanupStaleUpdateArtifacts()
}

func cleanupStaleUpdateArtifacts() {
	const staleAfter = time.Hour

	tempRoot := strings.TrimSpace(os.Getenv("TEMP"))
	if tempRoot == "" {
		tempRoot = os.TempDir()
	}
	if entries, err := os.ReadDir(tempRoot); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasPrefix(strings.ToLower(entry.Name()), "voice-to-text-update-") {
				continue
			}
			info, err := entry.Info()
			if err != nil || time.Since(info.ModTime()) < staleAfter {
				continue
			}
			_ = os.RemoveAll(filepath.Join(tempRoot, entry.Name()))
		}
	}

	executable, err := os.Executable()
	if err != nil {
		return
	}
	asidePrefix := strings.ToLower(filepath.Base(executable) + ".old.")
	entries, err := os.ReadDir(filepath.Dir(executable))
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !strings.HasPrefix(strings.ToLower(entry.Name()), asidePrefix) {
			continue
		}
		info, err := entry.Info()
		if err != nil || time.Since(info.ModTime()) < staleAfter {
			continue
		}
		_ = os.Remove(filepath.Join(filepath.Dir(executable), entry.Name()))
	}
}
