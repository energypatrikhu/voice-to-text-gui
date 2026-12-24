//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestBundledInterceptionDLLIsPresent(t *testing.T) {
	if len(bundledInterceptionDLL) < 2 || bundledInterceptionDLL[0] != 'M' || bundledInterceptionDLL[1] != 'Z' {
		t.Fatal("cached Interception DLL does not have a valid Windows executable signature")
	}

	digest := sha256.Sum256(bundledInterceptionDLL)
	const expectedSHA256 = "ab88164c11b1b48488772d4c3bfaa4509d5b0ae9dbc5a691dc4f96f0260443c8"
	if got := hex.EncodeToString(digest[:]); got != expectedSHA256 {
		t.Fatalf("cached Interception DLL SHA-256 mismatch: got %s", got)
	}
}
