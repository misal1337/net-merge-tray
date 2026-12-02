package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestInstallZipReplacesExeAndChangedDLL(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "my tray.exe") // the running exe may have any name
	os.WriteFile(exe, []byte("old exe"), 0o755)
	os.WriteFile(filepath.Join(dir, "wintun.dll"), []byte("old dll"), 0o644)
	data := makeZip(t, map[string]string{"net-merge-tray.exe": "new exe", "wintun.dll": "new dll"})
	if err := installZip(data, exe); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		exe: "new exe", exe + ".old": "old exe",
		filepath.Join(dir, "wintun.dll"): "new dll", filepath.Join(dir, "wintun.dll.old"): "old dll",
	} {
		if b, _ := os.ReadFile(path); string(b) != want {
			t.Errorf("%s = %q, want %q", filepath.Base(path), b, want)
		}
	}
}

func TestInstallZipLeavesSameDLLAlone(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "net-merge-tray.exe")
	os.WriteFile(exe, []byte("old exe"), 0o755)
	os.WriteFile(filepath.Join(dir, "wintun.dll"), []byte("dll"), 0o644)
	if err := installZip(makeZip(t, map[string]string{"net-merge-tray.exe": "new exe", "wintun.dll": "dll"}), exe); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "wintun.dll.old")); !os.IsNotExist(err) {
		t.Errorf("an unchanged wintun.dll was swapped")
	}
}

func TestInstallZipWithoutExeChangesNothing(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "net-merge-tray.exe")
	os.WriteFile(exe, []byte("old exe"), 0o755)
	if err := installZip(makeZip(t, map[string]string{"readme.txt": "x"}), exe); err == nil {
		t.Fatal("a zip without the exe was accepted")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old exe" {
		t.Errorf("exe changed to %q", b)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("left files behind: %v", entries)
	}
}

func TestDownloadChecksSHA256(t *testing.T) {
	body := []byte("zip bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/octet-stream" {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		w.Write(body)
	}))
	defer srv.Close()
	sum := sha256.Sum256(body)
	good := hex.EncodeToString(sum[:])
	if _, err := download(context.Background(), Release{URL: srv.URL, SHA256: good}); err != nil {
		t.Errorf("matching file refused: %v", err)
	}
	bad := strings.Repeat("0", 64)
	if _, err := download(context.Background(), Release{URL: srv.URL, SHA256: bad}); err == nil {
		t.Errorf("a file with the wrong SHA-256 was accepted")
	}
}

func TestLatestReleaseFindsZip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"v1.4","assets":[
			{"name":"other.txt","url":"https://api.github.com/x/1","digest":"sha256:` + strings.Repeat("a", 64) + `"},
			{"name":"net-merge-tray.zip","url":"https://api.github.com/repos/o/r/releases/assets/2","digest":"sha256:` + strings.Repeat("B", 64) + `"}]}`))
	}))
	defer srv.Close()
	old := apiBase
	apiBase = srv.URL
	defer func() { apiBase = old }()
	rel, err := LatestRelease(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel.Tag != "v1.4" || !strings.HasSuffix(rel.URL, "/assets/2") || rel.SHA256 != strings.Repeat("b", 64) {
		t.Errorf("got %+v", rel)
	}
}

func TestLatestReleaseNeedsDigest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"v1.4","assets":[{"name":"net-merge-tray.zip","url":"https://x/assets/2"}]}`))
	}))
	defer srv.Close()
	old := apiBase
	apiBase = srv.URL
	defer func() { apiBase = old }()
	if _, err := LatestRelease(context.Background()); err == nil {
		t.Error("a release without a SHA-256 was offered")
	}
}
