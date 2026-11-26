//go:build linux || darwin

package platform

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// SetAdapterEnabled takes a network interface down or brings it back up. It needs root, which the
// tray has.
func SetAdapterEnabled(name string, on bool) error {
	state := "down"
	if on {
		state = "up"
	}
	cmd := exec.Command("ip", "link", "set", "dev", name, state)
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("ifconfig", name, state)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %v: %s", strings.Join(cmd.Args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
