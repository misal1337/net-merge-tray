//go:build !windows

package platform

// PrimaryIndex and RouteCosts aren't worked out here: the tray keeps its adapters in the order it first
// saw them.
func PrimaryIndex() (int, bool) { return 0, false }

func RouteCosts() map[int]uint32 { return nil }

func AddressesChanged() {}
