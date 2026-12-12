package main

import (
	"testing"
	"time"
)

// The tray must start with no usable adapter (at sign-in Windows may have none up yet); other
// commands still refuse to start without one.
func TestBootWithNoAdapter(t *testing.T) {
	c := common{include: "no-such-adapter-xyz", rescan: time.Hour, auto: true, ipv6: "auto", mtu: 1500, stateDir: t.TempDir()}
	if _, _, err := c.boot(nil); err == nil {
		t.Fatal("without noneOK, boot with no adapter should fail")
	}
	c.noneOK = true
	sched, bal, err := c.boot(nil)
	if err != nil {
		t.Fatalf("tray boot with no adapter: %v", err)
	}
	if sched == nil || bal == nil {
		t.Fatal("no scheduler or balancer")
	}
	if n := len(sched.Snapshot()); n != 0 {
		t.Fatalf("want 0 slots, got %d", n)
	}
}
