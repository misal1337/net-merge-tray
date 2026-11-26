package tray

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"net-merge/internal/engine"
	"net-merge/internal/nics"
)

// Each adapter's row opens onto its public addresses: what the internet sees it as, over IPv4 and
// over IPv6. Each is asked through the adapter itself, in that family only, past the merged route.
var (
	publicIPv4URLs = []string{"https://api-ipv4.ip.sb/ip", "https://api.ipify.org"}
	publicIPv6URLs = []string{"https://api-ipv6.ip.sb/ip", "https://api6.ipify.org"}
)

const (
	publicIPEvery = 10 * time.Minute // a found address is asked again this often: it can change
	publicIPRetry = time.Minute      // after a failed lookup
)

// ipBook finds and remembers each adapter's public addresses. Its methods are safe from any goroutine.
type ipBook struct {
	mu    sync.Mutex
	byKey map[string]*ipEntry
}

type ipEntry struct {
	fam [2]ipFamily // IPv4, IPv6
}

type ipFamily struct {
	addr   string // "" until found
	failed bool   // the last lookup found nothing
	busy   bool
	next   time.Time
}

func newIPBook() *ipBook { return &ipBook{byKey: map[string]*ipEntry{}} }

// lines are the adapter's details in the menu, "label\tvalue": IPv4 while the adapter has an IPv4
// address, and IPv6 only once a public IPv6 address has been found through it.
func (b *ipBook) lines(s engine.SlotStats) []string {
	key := s.Name + "|" + s.IP + "|" + s.IP6 // a new local address can mean a new network behind it
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.byKey[key]
	if e == nil {
		e = &ipEntry{}
		b.byKey[key] = e
	}
	var out []string
	for f, local := range []string{s.IP, s.IP6} {
		if local == "" || s.Index <= 0 {
			continue
		}
		fam := &e.fam[f]
		if !fam.busy && !time.Now().Before(fam.next) {
			fam.busy = true
			go b.lookup(fam, s, f == 1)
		}
		switch {
		case fam.addr != "":
			out = append(out, familyLabel(f)+"\t"+fam.addr)
		case f == 1: // no public IPv6 found (yet): the line isn't shown
		case fam.failed:
			out = append(out, "IPv4\tUnavailable")
		default:
			out = append(out, "IPv4\tResolving…")
		}
	}
	return out
}

func familyLabel(f int) string {
	if f == 1 {
		return "IPv6"
	}
	return "IPv4"
}

func (b *ipBook) lookup(fam *ipFamily, s engine.SlotStats, v6 bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*logoTimeout)
	defer cancel()
	addr, err := publicAddr(ctx, s, v6)
	b.mu.Lock()
	defer b.mu.Unlock()
	fam.busy = false
	if err != nil {
		fam.failed = true
		if fam.addr == "" {
			fam.next = time.Now().Add(publicIPRetry)
		} else { // keep showing the one found before, and try again later
			fam.next = time.Now().Add(publicIPEvery)
		}
		return
	}
	fam.addr, fam.failed, fam.next = addr, false, time.Now().Add(publicIPEvery)
}

// publicAddr asks a "what is my IP" service through the adapter, over one family.
func publicAddr(ctx context.Context, s engine.SlotStats, v6 bool) (string, error) {
	local, network, urls := net.ParseIP(s.IP), "tcp4", publicIPv4URLs
	if v6 {
		local, network, urls = net.ParseIP(s.IP6), "tcp6", publicIPv6URLs
	}
	if local == nil {
		return "", errors.New("no address")
	}
	d := &net.Dialer{LocalAddr: &net.TCPAddr{IP: local}, Control: nics.ForceEgress(s.Index, v6), Timeout: logoTimeout}
	c := &http.Client{Timeout: logoTimeout, Transport: &http.Transport{
		DialContext:         func(ctx context.Context, _, addr string) (net.Conn, error) { return d.DialContext(ctx, network, addr) },
		TLSHandshakeTimeout: logoTimeout,
		DisableKeepAlives:   true,
	}}
	var errs []error
	for _, u := range urls {
		body, err := get(ctx, c, u)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		ip := net.ParseIP(strings.TrimSpace(string(body)))
		if ip == nil || (ip.To4() == nil) != v6 {
			errs = append(errs, fmt.Errorf("%s: not an address: %q", u, shorten(strings.TrimSpace(string(body)), 40)))
			continue
		}
		return ip.String(), nil
	}
	return "", errors.Join(errs...)
}
