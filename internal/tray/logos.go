package tray

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"net-merge/internal/engine"
	"net-merge/internal/logx"
	"net-merge/internal/nics"
)

// Each adapter's row shows its internet provider's logo. The provider is found from the adapter's
// public address, asked through that adapter, and the logo is the one logo set publishes per ASN.
const logoURL = "https://static.ui.com/asn/%d_101x101.png"

const (
	logoRetry    = 2 * time.Minute // first wait after a failed lookup, doubled up to logoRetryMax
	logoRetryMax = 30 * time.Minute
	logoTimeout  = 10 * time.Second
	logoMaxBytes = 1 << 20
)

// errNoLogo is a provider logo set has no logo for: the adapter keeps its plain icon, with no retry.
var errNoLogo = errors.New("no logo for this ASN")

var errMissing = errors.New("not found")

// logoBook finds and remembers each adapter's provider and logo. Its methods are safe from any
// goroutine.
type logoBook struct {
	mu    sync.Mutex
	byKey map[string]*logoEntry
	asns  map[int]image.Image // logos already decoded, shared by adapters on the same provider
}

// providerLook is what the menu knows about an adapter's provider so far.
type providerLook struct {
	isp  string      // the provider's name, "" until known
	logo image.Image // nil until found
	none bool        // the provider is known and has no logo: the row shows a globe
}

type logoEntry struct {
	providerLook
	asn      int // 0 until the provider is known
	done     bool
	busy     bool
	next     time.Time
	backoff  time.Duration
	attempts int
}

func newLogoBook() *logoBook {
	return &logoBook{byKey: map[string]*logoEntry{}, asns: map[int]image.Image{}}
}

// get returns what is known of the adapter's provider, and starts looking it up when due. A new
// address means a new lookup, as a different network may be behind it.
func (b *logoBook) get(s engine.SlotStats) providerLook {
	key := s.Name + "|" + s.IP + "|" + s.IP6
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.byKey[key]
	if e == nil {
		e = &logoEntry{backoff: logoRetry}
		b.byKey[key] = e
	}
	if !e.done && !e.busy && hasInternet(s) && s.Index > 0 && !time.Now().Before(e.next) {
		e.busy = true
		go b.lookup(e, s)
	}
	return e.providerLook
}

// remembered is what was found for the adapter with this name, under any address, for keeping once
// Windows turns it off and its address is gone.
func (b *logoBook) remembered(name string) (look providerLook, asn int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for key, e := range b.byKey {
		if strings.HasPrefix(key, name+"|") && e.asn != 0 {
			return e.providerLook, e.asn
		}
	}
	return providerLook{}, 0
}

// offline is a turned-off adapter's look from what was saved of it: its logo comes from memory or
// the disk cache, never the network, which it can't reach.
func (b *logoBook) offline(isp string, asn int, noLogo bool) providerLook {
	look := providerLook{isp: isp, none: noLogo}
	if asn == 0 || noLogo {
		return look
	}
	b.mu.Lock()
	img, ok := b.asns[asn]
	b.mu.Unlock()
	if !ok {
		data, err := os.ReadFile(logoCachePath(asn))
		if err != nil {
			return look
		}
		if img, err = png.Decode(bytes.NewReader(data)); err != nil {
			return look
		}
		b.mu.Lock()
		b.asns[asn] = img
		b.mu.Unlock()
	}
	look.logo = img
	return look
}

func (b *logoBook) lookup(e *logoEntry, s engine.SlotStats) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*logoTimeout)
	defer cancel()
	b.mu.Lock()
	asn := e.asn
	b.mu.Unlock()
	var err error
	if asn == 0 { // a retry after only the logo failed doesn't ask for the provider again
		var p provider
		if p, err = adapterProvider(ctx, s); err == nil {
			b.mu.Lock()
			e.asn, e.isp, asn = p.asn, p.name, p.asn
			b.mu.Unlock()
		}
	}
	var img image.Image
	if err == nil {
		img, err = b.logoFor(ctx, asn)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	e.busy = false
	switch {
	case err == nil:
		e.logo, e.done = img, true
	case errors.Is(err, errNoLogo):
		e.done, e.none = true, true
	default:
		e.attempts++
		if e.attempts <= 2 { // more would only repeat itself in the log
			logx.Printf("provider for %s: %v (next try in %s)\n", s.Name, err, e.backoff)
		}
		e.next = time.Now().Add(e.backoff)
		e.backoff = min(2*e.backoff, logoRetryMax)
	}
}

func (b *logoBook) logoFor(ctx context.Context, asn int) (image.Image, error) {
	b.mu.Lock()
	img, ok := b.asns[asn]
	b.mu.Unlock()
	if ok {
		return img, nil
	}
	img, err := fetchLogo(ctx, asn)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	b.asns[asn] = img
	b.mu.Unlock()
	return img, nil
}

// clientVia sends requests out through one adapter, past the merged route, as the probes do.
func clientVia(s engine.SlotStats) (*http.Client, error) {
	ip, network := net.ParseIP(s.IP), "tcp4"
	if ip == nil || s.State != "up" {
		ip, network = net.ParseIP(s.IP6), "tcp6"
	}
	if ip == nil {
		return nil, fmt.Errorf("no address")
	}
	d := &net.Dialer{LocalAddr: &net.TCPAddr{IP: ip}, Control: nics.ForceEgress(s.Index, network == "tcp6"), Timeout: logoTimeout}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return d.DialContext(ctx, network, addr)
		},
		TLSHandshakeTimeout: logoTimeout,
		DisableKeepAlives:   true,
	}
	return &http.Client{Transport: tr, Timeout: logoTimeout}, nil
}

// provider is the network behind an adapter's public address.
type provider struct {
	asn  int
	name string // as people know it, e.g. "Airtel Broadband"
}

var asOrg = regexp.MustCompile(`^AS(\d+)\s*(.*)$`)

// adapterProvider asks which network the adapter's public address belongs to. ip.sb comes first, as
// it names the service ("Airtel Broadband") where ipinfo.io names the company ("Bharti Airtel Ltd.,
// Telemedia Services"); ipinfo.io is there for when ip.sb is down or rate-limited.
func adapterProvider(ctx context.Context, s engine.SlotStats) (provider, error) {
	c, err := clientVia(s)
	if err != nil {
		return provider{}, err
	}
	var errs []error
	var geo struct {
		ASN          int
		ISP          string
		Organization string
	}
	if err := getJSON(ctx, c, "https://api.ip.sb/geoip", &geo); err == nil && geo.ASN > 0 {
		name := strings.TrimSpace(geo.ISP)
		if name == "" {
			name = strings.TrimSpace(geo.Organization)
		}
		return provider{asn: geo.ASN, name: tidyISP(name)}, nil
	} else if err != nil {
		errs = append(errs, err)
	}
	var info struct{ Org string }
	if err := getJSON(ctx, c, "https://ipinfo.io/json", &info); err == nil {
		if m := asOrg.FindStringSubmatch(strings.TrimSpace(info.Org)); m != nil {
			asn, _ := strconv.Atoi(m[1])
			return provider{asn: asn, name: tidyISP(m[2])}, nil
		}
		errs = append(errs, fmt.Errorf("ipinfo.io: no ASN in %q", info.Org))
	} else {
		errs = append(errs, err)
	}
	return provider{}, errors.Join(errs...)
}

// legalWords end a company's registered name, and are left off the menu.
var legalWords = map[string]bool{
	"limited": true, "ltd": true, "pvt": true, "private": true, "llc": true, "inc": true, "co": true,
	"corp": true, "corporation": true, "company": true, "gmbh": true, "plc": true, "pte": true,
	"sa": true, "s.a": true, "ag": true, "bv": true, "b.v": true, "srl": true, "oy": true, "ab": true,
}

// tidyISP shortens a registered name to what fits a menu: the part before a comma, without
// "Ltd.", "Pvt", "Inc." and the like at the end.
func tidyISP(name string) string {
	if i := strings.IndexByte(name, ','); i > 0 {
		name = name[:i]
	}
	words := strings.Fields(name)
	for len(words) > 1 && legalWords[strings.ToLower(strings.TrimRight(words[len(words)-1], "."))] {
		words = words[:len(words)-1]
	}
	return strings.Join(words, " ")
}

func getJSON(ctx context.Context, c *http.Client, url string, v any) error {
	body, err := get(ctx, c, url)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}

func get(ctx context.Context, c *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "net-merge")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("%s: %w", url, errMissing)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, logoMaxBytes))
}

// fetchLogo reads a provider's logo from the disk cache, or downloads and caches it.
func fetchLogo(ctx context.Context, asn int) (image.Image, error) {
	path := logoCachePath(asn)
	if b, err := os.ReadFile(path); err == nil {
		if img, err := png.Decode(bytes.NewReader(b)); err == nil {
			return img, nil
		}
	}
	b, err := get(ctx, &http.Client{Timeout: logoTimeout}, fmt.Sprintf(logoURL, asn))
	if errors.Is(err, errMissing) { // static.ui.com answers 403 or 404 for an ASN it has no logo for
		return nil, errNoLogo
	}
	if err != nil {
		return nil, fmt.Errorf("logo for AS%d: %w", asn, err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("logo for AS%d: %w", asn, err)
	}
	if path != "" && os.MkdirAll(filepath.Dir(path), 0o755) == nil {
		_ = os.WriteFile(path, b, 0o644) // only a cache: the logo is shown either way
	}
	return img, nil
}

func logoCachePath(asn int) string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "net-merge", "asn", strconv.Itoa(asn)+".png")
}
