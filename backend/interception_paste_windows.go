//go:build windows

package main

import (
	"fmt"
	"time"
)

// The target reads the clipboard after it has processed Ctrl+V, so restoring
// the previous content too early would paste that instead.
const pasteSettle = 300 * time.Millisecond

func (p *windowsPlatform) withClipboardText(text string, paste func() error) error {
	p.service.mu.RLock()
	app := p.service.app
	p.service.mu.RUnlock()
	if app == nil {
		return fmt.Errorf("clipboard is not available yet")
	}

	previous, hadText := app.Clipboard.Text()
	if !app.Clipboard.SetText(text) {
		return fmt.Errorf("could not write to the clipboard")
	}
	defer func() {
		if !hadText {
			return
		}
		time.Sleep(pasteSettle)
		if !app.Clipboard.SetText(previous) {
			p.service.log("Could not restore the clipboard", "Warning", false)
		}
	}()
	return paste()
}

func (p *windowsPlatform) pasteTextInterception(text string, inputDelay time.Duration) error {
	typer, err := p.interceptionBackend.typer(inputDelay, 0)
	if err != nil {
		return err
	}
	return p.withClipboardText(text, typer.Paste)
}

func (p *windowsPlatform) pasteTextWinAPI(text string, inputDelay time.Duration) error {
	return p.withClipboardText(text, func() error {
		return sendKeyboardInputsWithDelay([]keyboardInput{
			keyInput(vkLControl, true),
			keyInput('V', true),
			keyInput('V', false),
			keyInput(vkLControl, false),
		}, inputDelay)
	})
}
