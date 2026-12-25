package main

import "testing"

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
