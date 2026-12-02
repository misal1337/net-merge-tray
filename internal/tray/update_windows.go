package tray

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// selfUpdates: this fork's releases are Windows builds, so only Windows offers them.
const selfUpdates = true

// relaunchUpdated starts the exe now in place (the new version) with this run's own arguments, plus
// -updated (wait for this copy to exit) and -on when merging, so it carries on where this one stops.
func relaunchUpdated(merging bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, relaunchArgs(os.Args[1:], merging)...)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// relaunchArgs: the tray command first (the windowless build also runs with none), this run's flags without
// -on and -updated, then -updated and, when merging, -on.
func relaunchArgs(args []string, merging bool) []string {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		args = append([]string{"tray"}, args...)
	}
	out := []string{args[0]}
	for _, a := range args[1:] {
		name := strings.TrimLeft(a, "-")
		if i := strings.IndexByte(name, '='); i >= 0 {
			name = name[:i]
		}
		if name == "on" || name == "updated" {
			continue
		}
		out = append(out, a)
	}
	out = append(out, "-updated")
	if merging {
		out = append(out, "-on")
	}
	return out
}
