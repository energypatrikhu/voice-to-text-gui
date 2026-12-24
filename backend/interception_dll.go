package main

import _ "embed"

//go:embed resources/native/windows/amd64/interception.dll
var bundledInterceptionDLL []byte
