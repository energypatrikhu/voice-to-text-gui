package main

import "sync/atomic"

// SendInput uses this marker. winput's HID API does not expose Interception's
// Information field, so the active flag also suppresses our own HID output
// while a synchronous write is in progress.
const interceptionSyntheticInputTag uint32 = 0x56545447

var applicationSyntheticInputActive atomic.Bool

func beginApplicationSyntheticInput() func() {
	applicationSyntheticInputActive.Store(true)
	return func() {
		applicationSyntheticInputActive.Store(false)
	}
}

func isApplicationSyntheticInput(extra uintptr) bool {
	return uint32(extra) == interceptionSyntheticInputTag || applicationSyntheticInputActive.Load()
}
