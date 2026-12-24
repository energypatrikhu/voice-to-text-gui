//go:build windows

package main

import (
	"reflect"
	"testing"
)

func TestInterceptionBackendTracksLeftAndRightModifiersSeparately(t *testing.T) {
	backend := &interceptionKeyboardBackend{
		pressed: make(map[interceptionKeyIdentity]interceptionKeyboardStroke),
	}
	strokes := []interceptionKeyboardStroke{
		{Code: 0x1D, State: interceptionKeyE0}, // Right Ctrl down
		{Code: 0x1D, State: interceptionKeyDown}, // Left Ctrl down
	}
	backend.trackSentStrokes(strokes, len(strokes))

	if len(backend.pressed) != 2 {
		t.Fatalf("pressed key identities = %d, want separate left/right Ctrl entries", len(backend.pressed))
	}
	got := backend.pendingKeyUps()
	want := []interceptionKeyboardStroke{
		{Code: 0x1D, State: interceptionKeyUp, Information: interceptionSyntheticInputTag},
		{Code: 0x1D, State: interceptionKeyE0 | interceptionKeyUp, Information: interceptionSyntheticInputTag},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("modifier releases = %#v, want %#v", got, want)
	}
}

func TestInterceptionBackendTracksOnlyTheOutstandingRepeatedKey(t *testing.T) {
	backend := &interceptionKeyboardBackend{
		pressed: make(map[interceptionKeyIdentity]interceptionKeyboardStroke),
	}
	strokes := []interceptionKeyboardStroke{
		{Code: 0x1E, State: interceptionKeyDown},
		{Code: 0x1E, State: interceptionKeyUp},
		{Code: 0x1E, State: interceptionKeyDown},
		{Code: 0x1E, State: interceptionKeyUp},
	}
	backend.trackSentStrokes(strokes, 3)

	got := backend.pendingKeyUps()
	want := []interceptionKeyboardStroke{
		{Code: 0x1E, State: interceptionKeyUp, Information: interceptionSyntheticInputTag},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repeated-key recovery = %#v, want exactly one release %#v", got, want)
	}
}
