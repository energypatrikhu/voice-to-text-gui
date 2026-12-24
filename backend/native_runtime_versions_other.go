//go:build !windows

package main

func installedNativeRuntimeVersions() (string, string) {
	return "", ""
}
