//go:build windows

package main

import (
	"fmt"
	"time"
)

// The target reads the clipboard after it has processed Ctrl+V, so restoring
// the previous content too early would paste that instead.
const pasteSettle = 300 * time.Millisecond

func (p *windowsPlatform) pasteTextInterception(text string) error {
	typer, err := p.interceptionBackend.typer()
	if err != nil {
		return err
	}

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
		time.Sleep(pasteSettle)
		if hadText && !app.Clipboard.SetText(previous) {
			p.service.log("Could not restore the clipboard", "Warning", false)
		}
	}()
	return typer.Paste()
}
