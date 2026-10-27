package main

import "runtime/debug"

// Version is set at build time from the git commit:
//
//	-ldflags "-X main.Version=$(git describe --tags --always --dirty)"
//
// (scripts/build.sh and the CI do it). It reads "v1.0.5" on a tagged commit,
// "v1.0.5-2-g1bd5186" two commits later, with "-dirty" for uncommitted changes.
var Version = ""

func init() {
	if Version != "" {
		return
	}
	// Plain builds: the revision recorded by the Go toolchain.
	Version = "dev"
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	var rev string
	var dirty bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if rev != "" {
		Version = "g" + rev
		if dirty {
			Version += "-dirty"
		}
	}
}
