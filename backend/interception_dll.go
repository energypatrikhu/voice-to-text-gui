//go:build windows

package main

import _ "embed"

//go:embed cache/native/windows/amd64/interception.dll
var bundledInterceptionDLL []byte
