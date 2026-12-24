package main

import "testing"

func TestBundledInterceptionDLLIsPresent(t *testing.T) {
	if len(bundledInterceptionDLL) != 11264 {
		t.Fatalf("bundled interception.dll has unexpected size: %d bytes", len(bundledInterceptionDLL))
	}
	if len(bundledInterceptionDLL) < 2 || bundledInterceptionDLL[0] != 'M' || bundledInterceptionDLL[1] != 'Z' {
		t.Fatal("bundled interception.dll does not have a valid Windows executable signature")
	}
}
