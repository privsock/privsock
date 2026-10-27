//go:build !darwin && !windows

package i18n

import (
	"os"
	"strings"
)

// systemLanguages returns the preferred languages of the user (LANGUAGE is a
// colon separated list, as used by gettext).
func systemLanguages() []string {
	var out []string
	if v := os.Getenv("LANGUAGE"); v != "" {
		out = append(out, strings.Split(v, ":")...)
	}
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" && v != "C" && v != "POSIX" {
			out = append(out, v)
		}
	}
	return out
}
