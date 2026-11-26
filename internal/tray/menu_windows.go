package tray

import (
	"image"

	"fyne.io/systray"

	"net-merge/internal/winmenu"
)

// On Windows the menu is our own, drawn like the Windows 11 desktop context menu. systray still owns
// the icon; it just opens this instead of its native menu.
type menuItem = winmenu.Item

var (
	addMenuItem         = winmenu.AddMenuItem
	addMenuItemCheckbox = winmenu.AddMenuItemCheckbox
	addSeparator        = winmenu.AddSeparator
)

func startMenu() {
	winmenu.Start()
	systray.SetOnTapped(winmenu.Popup)
	systray.SetOnSecondaryTapped(winmenu.Popup)
}

// showsLogos turns on the providers' logos, which only this menu can draw.
const showsLogos = true

// addRename puts a Rename row at the bottom of an adapter's submenu. Its channel receives the name
// typed into it.
func addRename(adapter *menuItem) (*menuItem, <-chan string) {
	adapter.AddSubSeparator()
	it := adapter.AddSubMenuEdit("Rename")
	return it, it.EditedCh
}

// addToggle puts the Disable/Enable row in an adapter's submenu, under its speed caps.
func addToggle(adapter *menuItem) *menuItem {
	adapter.AddSubSeparator()
	return adapter.AddSubMenuItem(disableTitle, "")
}

// setDetails puts the small button after an adapter's name that opens its public addresses below it.
func setDetails(row *menuItem, head string, lines []string) { row.SetDetails(head, lines) }

// expandedCh tells when an adapter's details button opens or closes them.
func expandedCh(row *menuItem) <-chan bool { return row.ExpandedCh }

// setExpanded opens or closes an adapter's details as the user left them.
func setExpanded(row *menuItem, open bool) { row.SetExpanded(open) }

// showIPDialog opens the IP settings window.
func showIPDialog(d ipDialog) {
	f := d.form
	winmenu.ShowIPDialog(winmenu.IPDialog{
		Title: d.title, Subtitle: d.subtitle,
		IPAuto: f.IPAuto, IP: f.IP, Mask: f.Mask, Gateway: f.Gateway,
		DNSAuto: f.DNSAuto, DNS1: f.DNS1, DNS2: f.DNS2,
		DNSAutoNote: d.dnsAutoNote, FocusDNS: d.focusDNS,
		Validate: func(v winmenu.IPValues) string { return d.validate(ipForm(v)) },
		Submit:   func(v winmenu.IPValues) { d.submit(ipForm(v)) },
	})
}

// dialogDone closes the IP settings window, or shows why it couldn't save.
func dialogDone(errText string) { winmenu.DialogDone(errText) }

// addSubSeparator puts a dividing line in a submenu.
func addSubSeparator(it *menuItem) { it.AddSubSeparator() }

// setFaded draws a turned-off adapter's row see-through.
func setFaded(row *menuItem, faded bool) { row.SetFaded(faded) }

// setRenameText is what the Rename box starts with, and its grey hint: the adapter's own name.
func setRenameText(it *menuItem, current, adapter string) {
	if it != nil {
		it.SetEditText(current, adapter)
	}
}

// setAdapterLook gives an adapter row its provider's logo, a globe when the provider has none, or
// until then the icon for the adapter's kind, picked from its own name rather than the one shown.
func setAdapterLook(row *menuItem, adapter string, logo image.Image, noLogo bool) {
	row.SetIconName(adapter)
	row.SetLogo(logo, noLogo)
}
