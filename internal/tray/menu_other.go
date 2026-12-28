//go:build !windows

package tray

import (
	"image"
	"runtime"
	"strings"

	"fyne.io/systray"

	"net-merge/internal/icon"
	"net-merge/internal/nics"
)

type menuItem = systray.MenuItem

var (
	addMenuItem         = systray.AddMenuItem
	addMenuItemCheckbox = systray.AddMenuItemCheckbox
	addSeparator        = systray.AddSeparator
)

func startMenu(bool) {}

// The native menus have no text box or row pictures: renaming and logos are Windows only, and no
// provider lookups are made here.
const showsLogos = false

func addToggle(adapter *menuItem) *menuItem { return adapter.AddSubMenuItem(disableTitle, "") }

// The native menus can't fade a row; its title says " - Disabled" instead.
func setFaded(*menuItem, bool) {}

// The native menus can't open a row onto details: no public address lookups are made there.
func setDetails(*menuItem, string, []string) {}

func expandedCh(*menuItem) <-chan bool { return nil }
func setExpanded(*menuItem, bool)      {}
func addSubSeparator(*menuItem)        {}

func addRename(*menuItem) (*menuItem, <-chan string)      { return nil, nil }
func setRenameText(*menuItem, string, string)             {}
func setAdapterLook(*menuItem, string, image.Image, bool) {}

// setAdapterIcon shows the adapter's type (Wi-Fi, Ethernet, phone, other) beside its row.
func setAdapterIcon(it *menuItem, kind nics.Kind) {
	template, regular := icon.Adapter(string(kind))
	it.SetTemplateIcon(template, regular)
}

// setSymbol shows a menu row's icon.
func setSymbol(it *menuItem, name string) {
	template, regular := icon.Adapter(name)
	it.SetTemplateIcon(template, regular)
}

// setHeaderSymbol does nothing here: the first row keeps the speed icon whatever its state.
func setHeaderSymbol(*menuItem, string) {}

// leftToRight is U+200E, an invisible mark. In front of a row it keeps the row's numbers on the same
// side after an Arabic or Hebrew name.
const leftToRight = string(rune(0x200E))

// menuText makes an adapter row safe for the native menu. Windows reads "&" there as a keyboard
// mnemonic, so ISP names and aliases that contain one need it doubled.
func menuText(s string) string {
	if runtime.GOOS == "windows" {
		s = strings.ReplaceAll(s, "&", "&&")
	}
	return leftToRight + s
}
