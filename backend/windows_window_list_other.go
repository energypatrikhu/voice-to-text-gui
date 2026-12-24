//go:build !windows

package main

func (unsupportedPlatform) ListAvailableWindows() ([]AvailableWindow, error) {
	return nil, nil
}
