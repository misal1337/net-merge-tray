package tray

import (
	"net-merge/internal/logx"
	"net-merge/internal/state"
)

// An adapter's IP and DNS settings are set in Adapter Priority, not here.

func tick(it *menuItem, want bool) {
	if it.Checked() != want {
		if want {
			it.Check()
		} else {
			it.Uncheck()
		}
	}
}

func (u *trayUI) savePrefs() {
	if err := state.SavePrefs(u.stateDir, u.prefs); err != nil {
		u.lastErr = "settings: " + err.Error()
		logx.Printf("error: %v\n", err)
	}
}

// expand is a click on an adapter row's details button.
type expand struct {
	adapter string
	open    bool
}

// rememberExpand keeps the adapter's details open or closed across restarts.
func (u *trayUI) rememberExpand(e expand) {
	name := e.adapter
	if name == "" || u.prefs.Expanded[name] == e.open {
		return
	}
	if e.open {
		u.prefs.Expanded[name] = true
	} else {
		delete(u.prefs.Expanded, name)
	}
	u.savePrefs()
}
