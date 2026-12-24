package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const nativeRuntimeUpdateEvent = "native-runtime:updates"

type NativeRuntimeDependencyUpdate struct {
	InstalledVersion string `json:"installedVersion"`
	LatestVersion    string `json:"latestVersion,omitempty"`
	UpdateAvailable  bool   `json:"updateAvailable"`
	ReleaseURL       string `json:"releaseUrl,omitempty"`
	PublishedAt      string `json:"publishedAt,omitempty"`
	Error            string `json:"error,omitempty"`
}

type NativeRuntimeUpdateStatus struct {
	Checking        bool                           `json:"checking"`
	CheckedAt       string                         `json:"checkedAt,omitempty"`
	UpdateAvailable bool                           `json:"updateAvailable"`
	Whisper         NativeRuntimeDependencyUpdate  `json:"whisper"`
	Interception    NativeRuntimeDependencyUpdate  `json:"interception"`
	Error           string                         `json:"error,omitempty"`
}

type githubLatestRelease struct {
	TagName     string `json:"tag_name"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
}

func nativeRuntimeVersionTag(value string) string {
	value = strings.TrimSpace(value)
	if separator := strings.LastIndex(value, "@"); separator >= 0 {
		value = value[separator+1:]
	}
	return strings.TrimSpace(value)
}

func releaseVersionParts(value string) ([3]uint64, error) {
	var parts [3]uint64
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "v")
	value = strings.SplitN(value, "-", 2)[0]
	value = strings.SplitN(value, "+", 2)[0]
	segments := strings.Split(value, ".")
	if len(segments) != len(parts) {
		return parts, fmt.Errorf("unsupported release tag %q (expected major.minor.patch)", value)
	}
	for i, segment := range segments {
		number, err := strconv.ParseUint(segment, 10, 64)
		if err != nil {
			return parts, fmt.Errorf("invalid release tag %q: %w", value, err)
		}
		parts[i] = number
	}
	return parts, nil
}

func compareReleaseTags(installed, latest string) (int, error) {
	currentParts, err := releaseVersionParts(installed)
	if err != nil {
		return 0, err
	}
	latestParts, err := releaseVersionParts(latest)
	if err != nil {
		return 0, err
	}
	for i := range currentParts {
		if latestParts[i] > currentParts[i] {
			return 1, nil
		}
		if latestParts[i] < currentParts[i] {
			return -1, nil
		}
	}
	return 0, nil
}

func fetchLatestNativeRelease(ctx context.Context, owner, repository string) (githubLatestRelease, error) {
	var release githubLatestRelease
	url := "https://api.github.com/repos/" + owner + "/" + repository + "/releases/latest"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return release, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "voice-to-text-native-runtime-update-check")

	response, err := (&http.Client{Timeout: 12 * time.Second}).Do(request)
	if err != nil {
		return release, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		detail := strings.TrimSpace(string(body))
		if detail == "" {
			return release, fmt.Errorf("GitHub returned HTTP %s", response.Status)
		}
		return release, fmt.Errorf("GitHub returned HTTP %s: %s", response.Status, detail)
	}

	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&release); err != nil {
		return release, fmt.Errorf("decode GitHub release response: %w", err)
	}
	if release.Draft || release.Prerelease {
		return release, fmt.Errorf("GitHub returned a draft or prerelease instead of a stable release")
	}
	if strings.TrimSpace(release.TagName) == "" {
		return release, fmt.Errorf("GitHub returned a release without a tag")
	}
	if release.HTMLURL == "" {
		release.HTMLURL = "https://github.com/" + owner + "/" + repository + "/releases/tag/" + release.TagName
	}
	return release, nil
}

func checkNativeRuntimeDependency(
	ctx context.Context,
	owner, repository, installedVersion string,
) (NativeRuntimeDependencyUpdate, error) {
	result := NativeRuntimeDependencyUpdate{
		InstalledVersion: nativeRuntimeVersionTag(installedVersion),
	}
	if result.InstalledVersion == "" {
		err := fmt.Errorf("the installed runtime version is missing from the executable")
		result.Error = err.Error()
		return result, err
	}

	release, err := fetchLatestNativeRelease(ctx, owner, repository)
	if err != nil {
		result.Error = err.Error()
		return result, err
	}
	result.LatestVersion = release.TagName
	result.ReleaseURL = release.HTMLURL
	result.PublishedAt = release.PublishedAt

	comparison, err := compareReleaseTags(result.InstalledVersion, result.LatestVersion)
	if err != nil {
		result.Error = err.Error()
		return result, err
	}
	result.UpdateAvailable = comparison > 0
	return result, nil
}

func queryNativeRuntimeUpdates() NativeRuntimeUpdateStatus {
	whisperVersion, interceptionVersion := installedNativeRuntimeVersions()
	status := NativeRuntimeUpdateStatus{
		Whisper: NativeRuntimeDependencyUpdate{
			InstalledVersion: nativeRuntimeVersionTag(whisperVersion),
		},
		Interception: NativeRuntimeDependencyUpdate{
			InstalledVersion: nativeRuntimeVersionTag(interceptionVersion),
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 13*time.Second)
	defer cancel()

	var wait sync.WaitGroup
	wait.Add(2)
	go func() {
		defer wait.Done()
		status.Whisper, _ = checkNativeRuntimeDependency(
			ctx, "li-ruijie", "whisper-cpp-win-vulkan", whisperVersion,
		)
	}()
	go func() {
		defer wait.Done()
		status.Interception, _ = checkNativeRuntimeDependency(
			ctx, "oblitum", "Interception", interceptionVersion,
		)
	}()
	wait.Wait()

	status.CheckedAt = time.Now().UTC().Format(time.RFC3339)
	status.UpdateAvailable = status.Whisper.UpdateAvailable || status.Interception.UpdateAvailable
	var errors []string
	if status.Whisper.Error != "" {
		errors = append(errors, "Whisper: "+status.Whisper.Error)
	}
	if status.Interception.Error != "" {
		errors = append(errors, "Interception: "+status.Interception.Error)
	}
	status.Error = strings.Join(errors, "; ")
	return status
}

func (s *DesktopService) nativeRuntimeUpdateStatusSnapshot() NativeRuntimeUpdateStatus {
	s.nativeRuntimeUpdateMu.RLock()
	defer s.nativeRuntimeUpdateMu.RUnlock()
	return s.nativeRuntimeUpdates
}

func (s *DesktopService) beginNativeRuntimeUpdateCheck(force bool) bool {
	s.nativeRuntimeUpdateMu.Lock()
	if s.nativeRuntimeChecking || (!force && s.nativeRuntimeChecked) {
		s.nativeRuntimeUpdateMu.Unlock()
		return false
	}
	s.nativeRuntimeChecking = true
	s.nativeRuntimeChecked = true
	whisperVersion, interceptionVersion := installedNativeRuntimeVersions()
	s.nativeRuntimeUpdates = NativeRuntimeUpdateStatus{
		Checking: true,
		Whisper: NativeRuntimeDependencyUpdate{
			InstalledVersion: nativeRuntimeVersionTag(whisperVersion),
		},
		Interception: NativeRuntimeDependencyUpdate{
			InstalledVersion: nativeRuntimeVersionTag(interceptionVersion),
		},
	}
	status := s.nativeRuntimeUpdates
	s.nativeRuntimeUpdateMu.Unlock()

	s.emit(nativeRuntimeUpdateEvent, status)
	s.log("Checking for updates to pinned native runtimes (Whisper "+
		status.Whisper.InstalledVersion+", Interception "+status.Interception.InstalledVersion+").",
		"Info", false)
	return true
}

func (s *DesktopService) finishNativeRuntimeUpdateCheck() NativeRuntimeUpdateStatus {
	status := queryNativeRuntimeUpdates()
	s.nativeRuntimeUpdateMu.Lock()
	s.nativeRuntimeChecking = false
	s.nativeRuntimeUpdates = status
	s.nativeRuntimeUpdateMu.Unlock()

	s.emit(nativeRuntimeUpdateEvent, status)
	switch {
	case status.Error != "":
		s.log("Could not check all native runtime updates: "+status.Error, "Warning", false)
	case status.UpdateAvailable:
		var updates []string
		if status.Whisper.UpdateAvailable {
			updates = append(updates, "Whisper "+status.Whisper.InstalledVersion+" → "+status.Whisper.LatestVersion)
		}
		if status.Interception.UpdateAvailable {
			updates = append(updates, "Interception "+status.Interception.InstalledVersion+" → "+status.Interception.LatestVersion)
		}
		s.log("Native runtime update available: "+strings.Join(updates, "; ")+". The embedded versions were not changed.",
			"Warning", false)
	default:
		s.log("Pinned native runtimes are up to date (Whisper "+
			status.Whisper.InstalledVersion+"; Interception "+status.Interception.InstalledVersion+").",
			"Info", false)
	}
	return status
}

func (s *DesktopService) startNativeRuntimeUpdateCheck() {
	if s.beginNativeRuntimeUpdateCheck(false) {
		go s.finishNativeRuntimeUpdateCheck()
	}
}

// CheckNativeRuntimeUpdates performs an on-demand check. It never downloads or
// installs runtime files; it only compares the executable's embedded pins with
// the latest stable GitHub Releases.
func (s *DesktopService) CheckNativeRuntimeUpdates() NativeRuntimeUpdateStatus {
	if !s.beginNativeRuntimeUpdateCheck(true) {
		return s.nativeRuntimeUpdateStatusSnapshot()
	}
	return s.finishNativeRuntimeUpdateCheck()
}

// GetNativeRuntimeUpdateStatus returns the last startup or manual update check.
func (s *DesktopService) GetNativeRuntimeUpdateStatus() NativeRuntimeUpdateStatus {
	return s.nativeRuntimeUpdateStatusSnapshot()
}
