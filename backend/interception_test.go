package main

import (
	"errors"
	"slices"
	"testing"
	"time"
	"unsafe"
)

type fakeLayout struct{}

func (fakeLayout) Char(r rune) (uint16, uint8, bool) {
	switch r {
	case 'a':
		return 'A', 0, true
	case 'A':
		return 'A', 1, true
	case '@':
		return 'V', 6, true
	}
	return 0, 0, false
}

func (fakeLayout) Scan(vk uint16) (scanKey, error) { return scanKey{code: vk}, nil }

func testTyper(sent *[]keyboardInputData, unicode *string) *interceptionTyper {
	return &interceptionTyper{
		write: func(d keyboardInputData) (bool, error) {
			*sent = append(*sent, d)
			return true, nil
		},
		layout:  fakeLayout{},
		ready:   func() error { return nil },
		unicode: func(s string) error { *unicode += s; return nil },
		sleep:   func(time.Duration) {},
	}
}

func strokes(sent []keyboardInputData) (out [][2]uint16) {
	for _, d := range sent {
		out = append(out, [2]uint16{d.MakeCode, d.Flags})
	}
	return out
}

func TestKeyboardInputDataSize(t *testing.T) {
	if size := unsafe.Sizeof(keyboardInputData{}); size != 12 {
		t.Fatalf("size = %d, want 12", size)
	}
}

func TestKeyBalancesModifiersAndFallsBack(t *testing.T) {
	var sent []keyboardInputData
	var unicode string
	typer := testTyper(&sent, &unicode)
	for _, key := range []string{"A", "@", "€"} {
		if err := typer.Key(key); err != nil {
			t.Fatal(err)
		}
	}
	want := [][2]uint16{
		{0xA0, 0}, {'A', 0}, {'A', keyUp}, {0xA0, keyUp},
		{0xA5, 0}, {'V', 0}, {'V', keyUp}, {0xA5, keyUp},
	}
	if got := strokes(sent); !slices.Equal(got, want) || unicode != "€" {
		t.Fatalf("got %v %q", got, unicode)
	}
}

func TestFailedPressStillReleasesModifier(t *testing.T) {
	var sent []keyboardInputData
	var unicode string
	typer := testTyper(&sent, &unicode)
	typer.write = func(d keyboardInputData) (bool, error) {
		if d.MakeCode == 'A' {
			return false, errors.New("boom")
		}
		sent = append(sent, d)
		return true, nil
	}
	if err := typer.Key("A"); err == nil {
		t.Fatal("expected an error")
	}
	if got := strokes(sent); !slices.Equal(got, [][2]uint16{{0xA0, 0}, {0xA0, keyUp}}) {
		t.Fatalf("got %v", got)
	}
}

func TestRejectedStrokeIsRetried(t *testing.T) {
	var sent []keyboardInputData
	var unicode string
	typer := testTyper(&sent, &unicode)
	calls := 0
	typer.write = func(keyboardInputData) (bool, error) { calls++; return calls > 2, nil }
	if err := typer.Key("a"); err != nil || calls != 4 {
		t.Fatalf("calls = %d, err = %v", calls, err)
	}
}

func TestScanKeyExtendedFlags(t *testing.T) {
	for vk, want := range map[uint16]scanKey{
		0x25: {0x4B, keyE0}, // left arrow reported without E0
		0x64: {0x4B, 0},     // numpad 4 shares the scan code
		0x2C: {0x37, keyE0},
	} {
		if got, err := scanKeyFor(vk, 0x4B); err != nil || got != want {
			t.Errorf("vk 0x%02X: got %v, %v", vk, got, err)
		}
	}
}

func TestVirtualKeyNames(t *testing.T) {
	for name, want := range map[string]uint16{"f8": 0x77, "numpad9": 0x69, "Enter": 0x0D} {
		if got, ok := virtualKeyForName(name); !ok || got != want {
			t.Errorf("%s: got 0x%02X", name, got)
		}
	}
	if _, ok := virtualKeyForName("f"); ok {
		t.Error(`"f" is a character, not a function key`)
	}
}

func TestPasteSendsControlV(t *testing.T) {
	var sent []keyboardInputData
	var unicode string
	if err := testTyper(&sent, &unicode).Paste(); err != nil {
		t.Fatal(err)
	}
	want := [][2]uint16{{0xA2, 0}, {'V', 0}, {'V', keyUp}, {0xA2, keyUp}}
	if got := strokes(sent); !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}
