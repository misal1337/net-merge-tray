package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	exeInZip  = "net-merge-tray.exe"
	dllName   = "wintun.dll"
	maxZip    = 200 << 20
	oldSuffix = ".old"
	newSuffix = ".new"
)

// Install downloads rel's zip, checks it against the SHA-256 GitHub gave, and puts its tray exe in place of
// the running exe (and its wintun.dll in place of the one beside it, when it differs). The old files are
// renamed to .old: Windows lets a running exe and a loaded DLL be renamed, not replaced. Nothing is changed
// unless every step works. The caller then starts the new exe and exits.
func Install(ctx context.Context, rel Release) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	data, err := download(ctx, rel)
	if err != nil {
		return err
	}
	return installZip(data, exe)
}

func download(ctx context.Context, rel Release) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", "net-merge-tray")
	resp, err := (&http.Client{}).Do(req) // the context sets the deadline: the file is megabytes
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxZip+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxZip {
		return nil, fmt.Errorf("download: larger than %d MB", maxZip>>20)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != rel.SHA256 {
		return nil, fmt.Errorf("download: SHA-256 %s, but GitHub gives %s", got, rel.SHA256)
	}
	return data, nil
}

// installZip puts the zip's files in place of exe and the wintun.dll beside it.
func installZip(data []byte, exe string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	newExe, err := readEntry(zr, exeInZip)
	if err != nil {
		return err
	}
	if newExe == nil {
		return fmt.Errorf("the zip has no %s", exeInZip)
	}
	newDLL, err := readEntry(zr, dllName)
	if err != nil {
		return err
	}
	dll := filepath.Join(filepath.Dir(exe), dllName)
	if cur, err := os.ReadFile(dll); err == nil && bytes.Equal(cur, newDLL) {
		newDLL = nil // the same driver: leave the loaded one alone
	}

	if err := os.WriteFile(exe+newSuffix, newExe, 0o755); err != nil {
		return err
	}
	if newDLL != nil {
		if err := os.WriteFile(dll+newSuffix, newDLL, 0o644); err != nil {
			os.Remove(exe + newSuffix)
			return err
		}
	}
	dllSwapped := false
	if newDLL != nil {
		if err := swap(dll); err != nil {
			os.Remove(exe + newSuffix)
			os.Remove(dll + newSuffix)
			return err
		}
		dllSwapped = true
	}
	if err := swap(exe); err != nil {
		os.Remove(exe + newSuffix)
		if dllSwapped {
			unswap(dll)
		}
		return err
	}
	return nil
}

// readEntry returns the zip's file of that name (at any depth), or nil if it has none.
func readEntry(zr *zip.Reader, name string) ([]byte, error) {
	for _, f := range zr.File {
		if filepath.Base(filepath.FromSlash(f.Name)) != name || f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, maxZip))
	}
	return nil, nil
}

// swap renames path to path.old and path.new to path. A file that wasn't there yet just gets path.new.
func swap(path string) error {
	os.Remove(path + oldSuffix)
	had := true
	if err := os.Rename(path, path+oldSuffix); err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		had = false
	}
	if err := os.Rename(path+newSuffix, path); err != nil {
		if had {
			os.Rename(path+oldSuffix, path)
		}
		return err
	}
	return nil
}

// unswap puts path.old back as path.
func unswap(path string) {
	os.Remove(path)
	os.Rename(path+oldSuffix, path)
}

// CleanOld removes the .old files an update left behind. The exe that was replaced only lets go of them
// once it has exited, so this tries for a few seconds.
func CleanOld() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	for _, p := range []string{exe + oldSuffix, filepath.Join(filepath.Dir(exe), dllName+oldSuffix)} {
		for i := 0; i < 25; i++ {
			if err := os.Remove(p); err == nil || os.IsNotExist(err) {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
}
