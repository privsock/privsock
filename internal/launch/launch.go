// Package launch runs the external FreeRDP client and builds the PAM
// connection strings (RDP, SSH, databases) and the database command lines.
package launch

import "strings"

// Expand replaces {name} placeholders in tpl.
func Expand(tpl string, vars map[string]string) string {
	out := tpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	return out
}
