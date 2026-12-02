package tray

import (
	"context"
	"time"

	"net-merge/internal/logx"
	"net-merge/internal/update"
)

// The tray updates itself from this fork's GitHub releases. It asks shortly after it starts and then every 6
// hours; a newer release shows an "Update to vX.Y" row above Quit, and clicking it downloads the release,
// checks its SHA-256, puts the new exe in place of this one and restarts the tray, merging again if it was.
// Nothing is installed without that click.

const (
	updateFirst = 30 * time.Second // after start: at sign-in the network is often not up at once
	updateEvery = 6 * time.Hour    // releases are rare, and GitHub rate-limits anonymous requests
	updateRetry = 2 * time.Minute  // first wait after a failed check, doubled up to updateMax
	updateMax   = 30 * time.Minute
)

const updateTip = "Downloads the new version from GitHub, checks it and restarts the tray with it. Merging stops for a few seconds."

// updateTitle is the row's text. It starts with "Update to " or "Updating to ", which gives it the
// download icon in the drawn menu.
func updateTitle(tag string, installing, failed bool) string {
	switch {
	case installing:
		return "Updating to " + tag + "…"
	case failed:
		return "Update to " + tag + " (Failed, Click to Retry)"
	}
	return "Update to " + tag
}

// watchUpdates asks GitHub for the newest release and hands a newer one to the menu loop. It stays quiet
// when offline: the check is a convenience, not something to warn about.
func (u *trayUI) watchUpdates() {
	if !update.IsVersion(u.version) { // a build from source says "dev": nothing to compare
		return
	}
	wait, retry := updateFirst, updateRetry
	for {
		time.Sleep(wait)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		rel, err := update.LatestRelease(ctx)
		cancel()
		if err != nil {
			logx.Printf("update check: %v (next try in %s)\n", err, retry)
			wait, retry = retry, min(2*retry, updateMax)
			continue
		}
		wait, retry = updateEvery, updateRetry
		if update.Newer(u.version, rel.Tag) {
			u.newRelease <- rel // only the menu loop touches the menu
		}
	}
}

// offerUpdate shows the row for a newer release.
func (u *trayUI) offerUpdate(rel update.Release) {
	if u.updating {
		return
	}
	if rel.Tag != u.offer.Tag {
		logx.Printf("update check: %s is available\n", rel.Tag)
	}
	u.offer = rel
	u.updateItem.SetTitle(updateTitle(rel.Tag, false, false))
	u.updateItem.Show()
}

// startUpdate is the row's click: the download and install run aside, and installDone gets the outcome.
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
