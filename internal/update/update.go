// Package update asks GitHub for the newest release of the tray, and installs it in place of the running
// one (install.go).
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Repo is where releases are read from: this fork's own.
const Repo = "misal1337/net-merge-tray"

// ReleasesURL is the newest release's page: GitHub redirects it there.
const ReleasesURL = "https://github.com/" + Repo + "/releases/latest"

// Asset is the release file an update is installed from: the tray exe and wintun.dll in one zip.
const Asset = "net-merge-tray.zip"

// Release is the newest release: its tag, and the zip's download address and SHA-256 as GitHub gives them.
type Release struct {
	Tag    string
	URL    string // the asset's API address: unique to this upload, where a browser address can be cached
	SHA256 string // lower-case hex
}

// LatestRelease returns the newest release with its zip. It fails when the release has no zip or GitHub
// gives no SHA-256 for it, since an update must never be installed unchecked.
func LatestRelease(ctx context.Context) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+"/repos/"+Repo+"/releases/latest", nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "net-merge-tray")
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("github: %s", resp.Status)
	}
	var rel struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name   string `json:"name"`
			URL    string `json:"url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return Release{}, err
	}
	if rel.TagName == "" {
		return Release{}, fmt.Errorf("github: no tag_name in the release")
	}
	for _, a := range rel.Assets {
		if a.Name != Asset {
			continue
		}
		sum, ok := strings.CutPrefix(a.Digest, "sha256:")
		if !ok || len(sum) != 64 || a.URL == "" {
			return Release{}, fmt.Errorf("github: %s in %s has no SHA-256", Asset, rel.TagName)
		}
		return Release{Tag: rel.TagName, URL: a.URL, SHA256: strings.ToLower(sum)}, nil
	}
	return Release{}, fmt.Errorf("github: %s has no %s", rel.TagName, Asset)
}

var (
	client  = &http.Client{Timeout: 8 * time.Second}
	apiBase = "https://api.github.com" // tests point this at a local server
)

// Latest returns the tag of the newest release, e.g. "v0.3.4". GitHub leaves out prereleases.
func Latest(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+"/repos/"+Repo+"/releases/latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "net-merge")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github: %s", resp.Status)
	}
	var rel struct {
		TagName string `json:"tag_name"`
	}
	// A release carries its notes, so the reply can be tens of kB; the limit only guards against a
	// wrong server answering.
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return "", err
	}
	if rel.TagName == "" {
		return "", fmt.Errorf("github: no tag_name in the release")
	}
	return rel.TagName, nil
}

// IsVersion reports whether v starts with a version number ("0.3.3", "0.3.3-dev", "v1.2").
// A build from source says "dev", which is not one.
func IsVersion(v string) bool {
	_, ok := numbers(v)
	return ok
}

// Newer reports whether release tag latest is newer than current. Anything after the number is
// ignored, so a dev build of 0.3.3 still hears about 0.3.4.
func Newer(current, latest string) bool {
	c, ok := numbers(current)
	if !ok {
		return false
	}
	l, ok := numbers(latest)
	if !ok {
		return false
	}
	for i := range c {
		if c[i] != l[i] {
			return l[i] > c[i]
		}
	}
	return false
}

// numbers reads the leading dotted numbers, up to three: "v0.3.3-dev+1" -> 0.3.3.
func numbers(v string) ([3]int, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	var out [3]int
	n := 0
	for n < len(out) {
		i := 0
		for i < len(v) && v[i] >= '0' && v[i] <= '9' {
			i++
		}
		if i == 0 {
			break
		}
		x, err := strconv.Atoi(v[:i])
		if err != nil {
			return out, false
		}
		out[n] = x
		n++
		v = strings.TrimPrefix(v[i:], ".")
	}
	return out, n > 0
}
