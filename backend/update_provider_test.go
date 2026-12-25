package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

func TestIsReleaseVersion(t *testing.T) {
	valid := []string{"0.1.0", "1.2.3", "10.20.30", "1.2.3-beta.1", "1.2.3+build.7"}
	for _, version := range valid {
		if !isReleaseVersion(version) {
			t.Errorf("isReleaseVersion(%q) = false, want true", version)
		}
	}
	invalid := []string{"", "dev", "1", "1.2", "01.2.3", "v1.2.3", "1.2.3-"}
	for _, version := range invalid {
		if isReleaseVersion(version) {
			t.Errorf("isReleaseVersion(%q) = true, want false", version)
		}
	}
}

func TestMatchVoiceToTextReleaseAsset(t *testing.T) {
	assets := []github.ReleaseAsset{
		{Name: "SHA256SUMS"},
		{Name: "voice-to-text.exe"},
		{Name: "voice-to-text-windows-amd64.exe"},
	}
	request := updater.CheckRequest{Platform: "windows", Arch: "amd64"}
	if got := matchVoiceToTextReleaseAsset(request, assets); got != 1 {
		t.Fatalf("matcher selected asset %d, want 1", got)
	}
	request.Arch = "arm64"
	if got := matchVoiceToTextReleaseAsset(request, assets); got != -1 {
		t.Fatalf("matcher selected asset %d for unsupported architecture, want -1", got)
	}
}
