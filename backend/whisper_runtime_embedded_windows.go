//go:build windows

package main

import _ "embed"

//go:embed cache/native/windows/amd64/whisper-runtime.zip
var bundledWhisperRuntime []byte

//go:embed cache/native/windows/amd64/whisper-runtime-version.txt
var bundledWhisperRuntimeVersion string
