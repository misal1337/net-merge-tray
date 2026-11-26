package winmenu

import "strings"

// Segoe Fluent Icons code points (Segoe MDL2 Assets has the same ones, for Windows 10). They are drawn
// like text, in the row's ink colour, so they are black in light mode and white in dark mode.
const (
	iconNetwork  = ""
	iconWifi     = ""
	iconEthernet = ""
	iconPhone    = ""
	iconUSB      = ""
	iconBT       = ""
	iconSpeed    = ""
	iconPause    = ""
	iconPlay     = ""
	iconWarning  = ""
	iconSync     = ""
	iconGlobe    = ""
	iconLink     = ""
	iconPerson   = ""
	iconInfo     = ""
	iconDownload = ""
	iconPower    = ""
)

// The DNS row in the main menu and the Encrypted DNS row in its submenu.
const (
	iconDNS  = "" // World
	iconLock     = "" // Lock
	iconSettings = "" // Settings, on each adapter's IP settings row
)

// iconRename is on the Rename row in each adapter's submenu, and stays while it is a text box.
const iconRename = "" // Rename

// The row in each adapter's submenu that turns it off or back on, and its two icons.
const (
	disableWords = "Disable adapter"
	enableWords  = "Enable adapter"
	iconBlock    = "" // Cancel
	iconAccept   = "" // Accept
)

// iconMerged is the tick on the status row while connections are merged, drawn in the palette's green.
const iconMerged = "" // CompletedSolid

const mergedWords = " Connections Merged"

// mergedHead splits a status title like "3 Connections Merged  ·  Total ↓95 ↑7.2 Mbps" after the words
// that get the accent colour. ok is false for any other title.
func mergedHead(title string) (head, rest string, ok bool) {
	i := strings.Index(title, mergedWords)
	if i <= 0 || title[0] < '0' || title[0] > '9' {
		return "", "", false
	}
	end := i + len(mergedWords)
	return title[:end], title[end:], true
}

// iconFor picks a row's icon from its title. Titles change while the menu runs, so this is asked each
// time a row is drawn: "Start merging" and "Pause merging" swap icons by themselves. A row with no icon,
// like a speed limit in a submenu, returns "" and shows its check mark on the left instead.
func iconFor(title string, hasSub bool) string {
	switch {
	case strings.HasPrefix(title, "DNS:"):
		return iconDNS
	case strings.HasPrefix(title, "Encrypted DNS"):
		return iconLock
	case strings.HasPrefix(title, "IP settings"):
		return iconSettings
	}
	if hasSub { // an adapter, as "Wi-Fi:  ↓79 ↑7.0 Mbps  (31 flows via net-merge)"
		name, _, _ := strings.Cut(title, ":")
		return adapterIcon(name)
	}
	if _, _, merged := mergedHead(title); merged {
		return iconMerged
	}
	switch {
	case strings.HasPrefix(title, "Merging"):
		return iconSpeed
	case strings.HasPrefix(title, "Paused"), title == "Pause merging":
		return iconPause
	case strings.HasPrefix(title, "Error"):
		return iconWarning
	case strings.HasPrefix(title, "Turning on"):
		return iconSync
	case title == "net-merge":
		return iconNetwork
	case title == "Start merging":
		return iconPlay
	case strings.HasPrefix(title, "Use all adapters"):
		return iconGlobe
	case strings.HasPrefix(title, "Pause when"):
		return iconLink
	case title == "Start at sign-in":
		return iconPerson
	case strings.HasPrefix(title, "Update to"):
		return iconDownload
	case title == "dev", isVersion(title):
		return iconInfo
	case title == "Quit":
		return iconPower
	case title == disableWords:
		return iconBlock
	case title == enableWords:
		return iconAccept
	}
	return ""
}

func adapterIcon(name string) string {
	n := strings.ToLower(name)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(n, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("wi-fi", "wifi", "wlan", "wireless"):
		return iconWifi
	case has("iphone", "android", "phone", "cellular", "mobile", "tether", "rndis"):
		return iconPhone
	case has("bluetooth"):
		return iconBT
	case has("usb"):
		return iconUSB
	case has("ethernet", "local area connection", "lan"):
		return iconEthernet
	}
	return iconNetwork
}

// isVersion matches the version row, as "v0.3.6".
func isVersion(s string) bool {
	if len(s) < 2 || s[0] != 'v' {
		return false
	}
	for _, c := range s[1:] {
		if (c < '0' || c > '9') && c != '.' {
			return false
		}
	}
	return true
}
