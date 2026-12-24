//go:build windows

package main

import "testing"

func TestWindowsInputEventQueuePreservesMixedFIFO(t *testing.T) {
	queue := newWindowsInputEventQueue()
	want := []windowsInputEvent{
		{kind: windowsInputKeyboard, keyboard: keyboardHookEvent{VKCode: 0xA3, ScanCode: 0x1D, Flags: keyboardHookExtended, Message: wmKeyDown}},
		{kind: windowsInputMouse, mouse: mouseHookEvent{Message: 0x020B, MouseData: 1 << 16}},
		{kind: windowsInputKeyboard, keyboard: keyboardHookEvent{VKCode: 0x41, ScanCode: 0x1E, Message: wmKeyUp}},
		{kind: windowsInputMouse, mouse: mouseHookEvent{Message: 0x020C, MouseData: 1 << 16}},
	}

	for _, event := range want {
		queue.push(event)
	}

	for index, expected := range want {
		got, ok := queue.pop()
		if !ok {
			t.Fatalf("event %d was missing", index)
		}
		if got != expected {
			t.Fatalf("event %d = %#v, want %#v", index, got, expected)
		}
	}
	if _, ok := queue.pop(); ok {
		t.Fatal("queue returned an unexpected extra event")
	}
}

func TestWindowsInputEventQueueDoesNotDropLargeBursts(t *testing.T) {
	const eventCount = 10000
	queue := newWindowsInputEventQueue()

	for i := 0; i < eventCount; i++ {
		queue.push(windowsInputEvent{
			kind: windowsInputKeyboard,
			keyboard: keyboardHookEvent{
				VKCode: uint32(i%26) + 0x41,
				ScanCode: uint32(i),
				Message: wmKeyDown,
			},
		})
	}

	for i := 0; i < eventCount; i++ {
		event, ok := queue.pop()
		if !ok {
			t.Fatalf("queue dropped events after %d of %d", i, eventCount)
		}
		if got, want := event.keyboard.ScanCode, uint32(i); got != want {
			t.Fatalf("event %d has scan code %d, want %d", i, got, want)
		}
	}
	if _, ok := queue.pop(); ok {
		t.Fatal("queue contained events after draining the expected burst")
	}
}

func TestWindowsInputEventQueueCoalescesWakeupsWithoutLosingEvents(t *testing.T) {
	queue := newWindowsInputEventQueue()
	for i := 0; i < 10; i++ {
		queue.push(windowsInputEvent{
			kind: windowsInputKeyboard,
			keyboard: keyboardHookEvent{ScanCode: uint32(i), Message: wmKeyDown},
		})
	}

	select {
	case <-queue.wake:
	default:
		t.Fatal("queue push did not signal the consumer")
	}

	for i := 0; i < 10; i++ {
		event, ok := queue.pop()
		if !ok || event.keyboard.ScanCode != uint32(i) {
			t.Fatalf("event %d = %#v, present=%t", i, event, ok)
		}
	}
	if _, ok := queue.pop(); ok {
		t.Fatal("unexpected queued event after wakeup drain")
	}
}
