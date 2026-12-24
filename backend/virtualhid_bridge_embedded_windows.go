//go:build windows

package main

import (
	"embed"
)

//go:embed resources/native/windows/amd64/libvirtualhid-bridge.dll
var bundledVirtualHIDBridge []byte

//go:embed resources/licenses/libvirtualhid-MIT.txt resources/licenses/HIDMaestro-MIT.txt resources/licenses/lizardbyte-common-MIT.txt
var virtualHIDLicenseNotices embed.FS
