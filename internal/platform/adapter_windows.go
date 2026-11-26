package platform

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// SetAdapterEnabled turns a network adapter off or on in Windows, as its Disable and Enable in
// Network Connections do. It needs admin rights, which the tray has. name is the adapter's name in
// Windows, as "Ethernet 3".
func SetAdapterEnabled(name string, on bool) error {
	if name == "" || strings.ContainsAny(name, "\"\r\n") {
		return fmt.Errorf("adapter name %q can't be passed to Windows", name)
	}
	admin := "disabled"
	if on {
		admin = "enabled"
	}
	// netsh reads its own command line, so it is written out exactly: Go's quoting would wrap the
	// whole name=... token in quotes, which netsh doesn't read as a name.
	err := runLine("netsh", `netsh interface set interface name="`+name+`" admin=`+admin)
	if err == nil {
		return nil
	}
	// Some adapters (Wi-Fi on a few drivers) refuse netsh; the NetAdapter cmdlets disable the device.
	verb := "Disable-NetAdapter"
	if on {
		verb = "Enable-NetAdapter"
	}
	ps := verb + " -Name '" + strings.ReplaceAll(name, "'", "''") + "' -Confirm:$false -ErrorAction Stop"
	if err2 := run("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ps); err2 != nil {
		return fmt.Errorf("%v; %v", err, err2)
	}
	return nil
}

// runLine runs exe with this exact command line, hidden.
func runLine(exe, line string) error {
	path, err := exec.LookPath(exe)
	if err != nil {
		return err
	}
	cmd := exec.Command(path)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: line, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %v: %s", line, err, strings.TrimSpace(string(out)))
	}
	return nil
}
