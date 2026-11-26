//go:build !windows

package tray

import (
	"image"

	"fyne.io/systray"
)

type menuItem = systray.MenuItem

var (
	addMenuItem         = systray.AddMenuItem
	addMenuItemCheckbox = systray.AddMenuItemCheckbox
	addSeparator        = systray.AddSeparator
)

func startMenu() {}

// The native menus have no text box or row pictures: renaming and logos are Windows only, and no
// provider lookups are made here.
const showsLogos = false

func addToggle(adapter *menuItem) *menuItem { return adapter.AddSubMenuItem(disableTitle, "") }

// The native menus can't fade a row; its title says " - Disabled" instead.
func setFaded(*menuItem, bool) {}

// The native menus can't open a row onto details: no public address lookups are made there.
func setDetails(*menuItem, string, []string) {}

func expandedCh(*menuItem) <-chan bool { return nil }
func setExpanded(*menuItem, bool)       {}
func addSubSeparator(*menuItem)         {}
func showIPDialog(ipDialog)             {}
func dialogDone(string)                 {}

func addRename(*menuItem) (*menuItem, <-chan string)      { return nil, nil }
func setRenameText(*menuItem, string, string)             {}
func setAdapterLook(*menuItem, string, image.Image, bool) {}
