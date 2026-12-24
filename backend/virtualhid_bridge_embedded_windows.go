//go:build windows

package main

import _ "embed"

//go:embed resources/native/windows/amd64/libvirtualhid-bridge.dll
var bundledVirtualHIDBridge []byte
