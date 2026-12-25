//go:build !windows

package main

import (
	"context"
	"errors"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

func runUpdateHelperMode() bool { return false }

func cleanupPreviousUpdateArtifacts() {}

func stageAndStartUpdateHelper(
	_ context.Context,
	_ updater.Provider,
	_ *updater.Release,
	_ func(written, total int64),
) error {
	return errors.New("portable self-updates are currently supported on Windows only")
}
