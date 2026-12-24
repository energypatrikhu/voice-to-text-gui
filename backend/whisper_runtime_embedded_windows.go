//go:build windows

package main

import _ "embed"

//go:embed resources/native/windows/amd64/whisper-runtime.zip
var bundledWhisperRuntime []byte
