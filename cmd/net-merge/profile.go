package main

import (
	"os"
	"runtime/pprof"
	"strconv"
	"time"

	"net-merge/internal/logx"
)

// profileCPU records where the tray spends its CPU, for diagnosis only: with NETMERGE_CPUPROFILE set to
// a file path it profiles the first NETMERGE_CPUPROFILE_SECONDS (default 120) and writes the file, for
// `go tool pprof`. Without the variable it does nothing.
func profileCPU() {
	path := os.Getenv("NETMERGE_CPUPROFILE")
	if path == "" {
		return
	}
	secs, err := strconv.Atoi(os.Getenv("NETMERGE_CPUPROFILE_SECONDS"))
	if err != nil || secs <= 0 {
		secs = 120
	}
	f, err := os.Create(path)
	if err != nil {
		logx.Printf("warning: cpu profile: %v\n", err)
		return
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		logx.Printf("warning: cpu profile: %v\n", err)
		f.Close()
		return
	}
	time.AfterFunc(time.Duration(secs)*time.Second, func() {
		pprof.StopCPUProfile()
		f.Close()
		logx.Printf("cpu profile written to %s\n", path)
	})
}
