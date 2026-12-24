//go:build windows

package main

import _ "embed"

//go:embed cache/native/windows/amd64/interception.dll
var bundledInterceptionDLL []byte

//go:embed cache/native/windows/amd64/install-interception.exe
var bundledInterceptionInstaller []byte

//go:embed cache/native/windows/amd64/interception-version.txt
var bundledInterceptionVersion string
