package tray

import "testing"

func TestCheckIPForm(t *testing.T) {
	ok := func(v ipForm, ip, mask, gw string) {
		t.Helper()
		gotIP, gotMask, gotGW, msg := checkIPForm(v)
		if msg != "" || gotIP != ip || gotMask != mask || gotGW != gw {
			t.Errorf("%+v: got %q %q %q %q, want %q %q %q", v, gotIP, gotMask, gotGW, msg, ip, mask, gw)
		}
	}
	bad := func(v ipForm) {
		t.Helper()
		if _, _, _, msg := checkIPForm(v); msg == "" {
			t.Errorf("%+v: accepted", v)
		}
	}
	dns := func(f ipForm) ipForm { f.DNSAuto = true; return f }
	ok(dns(ipForm{IP: "192.168.1.50", Mask: "255.255.255.0", Gateway: "192.168.1.1"}), "192.168.1.50", "255.255.255.0", "192.168.1.1")
	ok(dns(ipForm{IP: "192.168.1.50/24", Gateway: "192.168.1.1"}), "192.168.1.50", "255.255.255.0", "192.168.1.1")
	ok(dns(ipForm{IP: "10.0.0.5", Mask: "16"}), "10.0.0.5", "255.255.0.0", "")
	ok(dns(ipForm{IPAuto: true}), "", "", "")
	ok(ipForm{IPAuto: true, DNS1: "1.1.1.1", DNS2: "2606:4700:4700::1111"}, "", "", "")
	bad(dns(ipForm{IP: "192.168.1.300", Mask: "24"}))
	bad(dns(ipForm{IP: "192.168.1.50", Mask: "255.0.255.0"}))
	bad(dns(ipForm{IP: "192.168.1.0", Mask: "24"}))
	bad(dns(ipForm{IP: "192.168.1.255", Mask: "24"}))
	bad(dns(ipForm{IP: "192.168.1.50", Mask: "24", Gateway: "192.168.2.1"}))
	bad(dns(ipForm{IP: "192.168.1.50", Mask: "24", Gateway: "192.168.1.50"}))
	bad(dns(ipForm{IP: "192.168.1.50"}))
	bad(ipForm{IPAuto: true})                // manual DNS with no server
	bad(ipForm{IPAuto: true, DNS1: "1.1.1"}) // not an address
}
