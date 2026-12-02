//go:build !windows

package tray

import "errors"

// selfUpdates: this fork's releases are Windows builds, so other systems are never offered one.
const selfUpdates = false

func relaunchUpdated(bool) error { return errors.New("updates are installed on Windows only") }
