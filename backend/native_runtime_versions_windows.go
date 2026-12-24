//go:build windows

package main

import "strings"

func installedNativeRuntimeVersions() (string, string) {
	return strings.TrimSpace(bundledWhisperRuntimeVersion), strings.TrimSpace(bundledInterceptionVersion)
}
