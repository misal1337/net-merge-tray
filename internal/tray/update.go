package tray

import (
	"context"
	"strings"
	"time"

	"net-merge/internal/logx"
	"net-merge/internal/update"
)

// The tray updates itself from this fork's GitHub releases. A row above Quit always shows the version
// ("Version 1.4", then "Version 1.4 · Up to Date" once GitHub has answered); clicking it checks at once.
// The tray also asks shortly after it starts and then once a day. A newer release turns the row into
// "Update to vX.Y", and clicking that downloads the release, checks its SHA-256, puts the new exe in place
// of this one and restarts the tray, merging again if it was. Nothing is installed without that click.

const (
	updateFirst = 30 * time.Second // after start: at sign-in the network is often not up at once
	updateEvery = 24 * time.Hour   // once a day: releases are rare
	updateRetry = 2 * time.Minute  // first wait after a failed check, doubled up to updateMax
	updateMax   = 30 * time.Minute
)

const (
	updateTip  = "Downloads the new version from GitHub, checks it and restarts the tray with it. Merging stops for a few seconds."
	versionTip = "Click to check GitHub for a newer version now. The tray also checks once a day."
)

// updateTitle is the row's text while a newer release is offered. It starts with "Update to " or
// "Updating to ", which gives it the download icon in the drawn menu.
func updateTitle(tag string, installing, failed bool) string {
	switch {
	case installing:
		return "Updating to " + tag + "…"
	case failed:
		return "Update to " + tag + " (Failed, Click to Retry)"
	}
	return "Update to " + tag
}

// Where the last check left things, for the row's text when nothing newer is offered.
const (
	checkNone    = iota // not asked yet (or a quiet check failed)
	checkRunning        // a click is waiting for GitHub
	checkCurrent        // GitHub's newest is this version (or older)
	checkFailed         // a click's check failed
)

// versionTitle is the row's text when nothing newer is offered. "Version …" gets the info icon and
// "Checking for Updates…" the sync icon in the drawn menu.
func versionTitle(version string, state int) string {
	v := "Version " + strings.TrimPrefix(version, "v")
	switch state {
	case checkRunning:
		return "Checking for Updates…"
	case checkCurrent:
		return v + " · Up to Date"
	case checkFailed:
		return v + " · Couldn't Check (Click to Retry)"
	}
	return v
}

// checkResult is one answer from GitHub, for the menu loop.
type checkResult struct {
	rel    update.Release
	err    error
	manual bool // the row was clicked: say how it went even when nothing is newer
}

// watchUpdates asks GitHub for the newest release on its own schedule and whenever the row is clicked,
// and hands each answer to the menu loop. A failed scheduled check stays quiet (the check is a
// convenience, not something to warn about) and is retried sooner.
func (u *trayUI) watchUpdates() {
	if !update.IsVersion(u.version) { // a build from source says "dev": nothing to compare
		return
	}
	wait, retry := updateFirst, updateRetry
	for {
		timer := time.NewTimer(wait)
		manual := false
		select {
		case <-timer.C:
		case <-u.checkNow:
			timer.Stop()
			manual = true
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		rel, err := update.LatestRelease(ctx)
		cancel()
		if err != nil {
			logx.Printf("update check: %v (next try in %s)\n", err, retry)
			wait, retry = retry, min(2*retry, updateMax)
		} else {
			wait, retry = updateEvery, updateRetry
		}
		u.checked <- checkResult{rel, err, manual} // only the menu loop touches the menu
	}
}

// showUpdateCheck puts an answer from GitHub on the row.
func (u *trayUI) showUpdateCheck(r checkResult) {
	if u.updating {
		return
	}
	switch {
	case r.err == nil && update.Newer(u.version, r.rel.Tag):
		if r.rel.Tag != u.offer.Tag {
			logx.Printf("update check: %s is available\n", r.rel.Tag)
		}
		u.offer = r.rel
		u.updateItem.SetTitle(updateTitle(r.rel.Tag, false, false))
		u.updateItem.SetTooltip(updateTip)
	case u.offer.Tag != "": // an offer stays up even if a later check fails
	case r.err == nil:
		u.updateItem.SetTitle(versionTitle(u.version, checkCurrent))
	case r.manual:
		u.updateItem.SetTitle(versionTitle(u.version, checkFailed))
	default:
		u.updateItem.SetTitle(versionTitle(u.version, checkNone))
	}
}

// rowClicked: with a newer release offered it installs it; otherwise it asks GitHub now.
func (u *trayUI) rowClicked() {
	if u.offer.Tag != "" {
		u.startUpdate()
		return
	}
	if !update.IsVersion(u.version) || u.updating {
		return
	}
	select {
	case u.checkNow <- struct{}{}:
		u.updateItem.SetTitle(versionTitle(u.version, checkRunning))
	default: // a check is already waiting to run
	}
}

// startUpdate installs the offered release: the download and install run aside, and installDone gets the
// outcome.
func (u *trayUI) startUpdate() {
	if u.updating || u.offer.Tag == "" {
		return
	}
	u.updating = true
	u.updateItem.SetTitle(updateTitle(u.offer.Tag, true, false))
	rel := u.offer
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		u.installDone <- update.Install(ctx, rel)
	}()
}

// finishUpdate starts the new exe and says whether this one should quit now.
func (u *trayUI) finishUpdate(err error) bool {
	if err == nil {
		err = relaunchUpdated(u.tun.IsOn())
		if err == nil {
			logx.Printf("update: installed %s, restarting\n", u.offer.Tag)
			return true
		}
	}
	u.updating = false
	u.lastErr = "update: " + err.Error()
	logx.Printf("error: %s\n", u.lastErr)
	u.updateItem.SetTitle(updateTitle(u.offer.Tag, false, true))
	return false
}

// updateClicks is the row's click channel, or nil (never ready) where there is no row.
func (u *trayUI) updateClicks() <-chan struct{} {
	if u.updateItem == nil {
		return nil
	}
	return u.updateItem.ClickedCh
}
