package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"net-merge/internal/logx"
	"net-merge/internal/platform"
	"net-merge/internal/state"
	"net-merge/internal/tray"
	"net-merge/internal/tun"
	"net-merge/internal/update"
)

func cmdTray(args []string) {
	fs := flag.NewFlagSet("tray", flag.ExitOnError)
	var c common
	c.register(fs)
	hidden := fs.Bool("hidden", true, "hide the console window of the elevated process")
	startOn := fs.Bool("on", false, "start merging at once (default: start paused, until Start merging is clicked)")
	startOff := fs.Bool("off", true, "start paused; the default, kept for older shortcuts")
	autoPause := fs.Bool("auto-pause", true, "pause by itself when fewer than two connections work, and resume when two do (pausing by hand always wins)")
	updated := fs.Bool("updated", false, "started by the tray's own update: wait for the old copy to exit first")
	fs.Parse(args)

	if !platform.IsAdmin() {
		child := append([]string{"tray"}, args...)
		if c.stateDir != state.DefaultDir() { // the macOS passwordless rule only matches a bare `tray`
			child = append(child, "-state-dir", c.stateDir)
		}
		if err := platform.RelaunchTray(child, *hidden); err != nil {
			die(err)
		}
		fmt.Println("Approve the admin prompt. Look for the net-merge icon in the system tray (^ overflow arrow) or menu bar.")
		return
	}
	if *updated { // the copy that installed this one is still turning off and exiting
		for i := 0; i < 150 && platform.InstanceRunning(); i++ {
			time.Sleep(200 * time.Millisecond)
		}
	}
	update.CleanOld() // the files an update replaced, once the old copy has let go of them
	if !platform.SingleInstance() {
		fmt.Println("net-merge is already running.")
		return
	}
	if c.logFile == "" {
		c.stats = 0 // nobody is watching a hidden console
		if !platform.HasConsole() {
			c.logFile = filepath.Join(c.stateDir, "net-merge.log") // windowless build: keep a log for diagnosis
		}
	}
	if err := c.setup(); err != nil {
		die(err)
	}
	if err := platform.CheckDriver(); err != nil {
		die(err)
	}

	t := tun.New(nil)
	t.MTU = c.mtu
	mode := func() string {
		if t.IsOn() {
			return "system-wide (tray)"
		}
		return ""
	}
	// The tray starts whatever the network's state (at sign-in Windows may have no adapter up yet,
	// or one may be unplugged or missing): it must not fail, the rescan adds adapters later.
	c.noneOK = true
	sched, bal, err := c.boot(mode)
	if err != nil {
		die(err)
	}
	t.B = bal

	// Started at sign-in this process can beat the desktop shell by a fraction of a second. With no
	// taskbar the tray library fails to create the icon and never becomes ready, so wait for it.
	if !platform.WaitForTray(3 * time.Minute) {
		logx.Printf("warning: taskbar not found after 3 minutes, trying anyway\n")
	}
	ready := make(chan struct{})
	go func() { // safety net: if the icon still can't be created, exit so autostart can retry
		select {
		case <-ready:
		case <-time.After(30 * time.Second):
			logx.Printf("error: tray icon did not initialise within 30s; exiting so autostart can restart it\n")
			os.Exit(4)
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { // logout, `launchctl bootout`, kill: turn off cleanly instead of leaving routes behind
		<-sig
		t.Close()
		state.Clear(c.stateDir)
		os.Exit(0)
	}()
	_ = startOff // paused is the default either way; only -on starts merging
	profileCPU()
	autoPauseVal := *autoPause
	autoPauseSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "auto-pause" {
			autoPauseSet = true
		}
	})
	if !autoPauseSet {
		if prefs, err := state.LoadTrayPreferences(c.stateDir); err == nil && prefs.AutoPause != nil {
			autoPauseVal = *prefs.AutoPause
		}
	}
	tray.Run(t, sched, bal, c.stateDir, version, *startOn, autoPauseVal, ready)
}
