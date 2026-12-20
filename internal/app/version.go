package app

import "runtime/debug"

// Version is set at build time from the git commit:
//
//	-ldflags "-X privsock/internal/app.Version=$(git describe --tags --always --dirty)"
//
// (scripts/build.sh and the CI do it). It reads "v1.0.5" on a tagged commit,
// "v1.0.5-2-g1bd5186" two commits later, with "-dirty" for uncommitted changes.
var Version = ""

// Copyright is the copyright notice shown in the About boxes.
const Copyright = "© 2026 Jérôme Coste (Kalybus)"

func init() {
	if Version != "" {
		return
	}
	// Plain builds: the revision recorded by the Go toolchain.
	info, _ := debug.ReadBuildInfo()
	Version = buildInfoVersion(info)
}

// buildInfoVersion derives the version of a plain build from the VCS settings
// recorded by the Go toolchain: "g1bd5186", "g1bd5186-dirty", or "dev".
func buildInfoVersion(info *debug.BuildInfo) string {
	if info == nil {
		return "dev"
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
	if rev == "" {
		return "dev"
	}
	if dirty {
		return "g" + rev + "-dirty"
	}
	return "g" + rev
}
