package tray

import (
	"reflect"
	"strings"
	"testing"
)

func TestRelaunchArgs(t *testing.T) {
	for _, c := range []struct {
		args    []string
		merging bool
		want    string
	}{
		{nil, false, "tray -updated"},                                // the windowless build, started bare
		{[]string{"tray"}, true, "tray -updated -on"},                // the sign-in task
		{[]string{"tray", "-on"}, false, "tray -updated"},            // paused now: stay paused
		{[]string{"-on", "-auto-pause=false"}, true, "tray -auto-pause=false -updated -on"},
		{[]string{"tray", "--updated", "-mtu", "1400"}, false, "tray -mtu 1400 -updated"},
	} {
		if got := strings.Join(relaunchArgs(c.args, c.merging), " "); got != c.want {
			t.Errorf("relaunchArgs(%q, %v) = %q, want %q", c.args, c.merging, got, c.want)
		}
	}
}

func TestVersionTitles(t *testing.T) {
	got := []string{versionTitle("1.4", checkNone), versionTitle("v1.4", checkCurrent), versionTitle("1.4", checkRunning), versionTitle("1.4", checkFailed)}
	want := []string{"Version 1.4", "Version 1.4 · Up to Date", "Checking for Updates…", "Version 1.4 · Couldn't Check (Click to Retry)"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("titles = %q", got)
	}
}

func TestUpdateTitlesGetTheDownloadIcon(t *testing.T) {
	got := []string{updateTitle("v1.4", false, false), updateTitle("v1.4", true, false), updateTitle("v1.4", false, true)}
	want := []string{"Update to v1.4", "Updating to v1.4…", "Update to v1.4 (Failed, Click to Retry)"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("titles = %q", got)
	}
}
