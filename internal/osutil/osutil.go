// Package osutil holds the system helpers shared by the packages that start
// programs or hand files to the system: opening a file with its default
// application, starting a program the application does not follow, private
// temporary files for secrets, shell quoting and splitting.
package osutil

import (
	"os/exec"
	"strings"

	"privsock/internal/i18n"
)

// StartDetached starts a program the application does not follow (a
// terminal, a file opener) and reaps it when it exits, so that it does not
// stay a zombie process.
func StartDetached(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// SplitArgs splits a command line honouring single and double quotes.
func SplitArgs(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inArg := false
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			inArg = true
		case r == ' ' || r == '\t' || r == '\n':
			if inArg {
				args = append(args, cur.String())
				cur.Reset()
				inArg = false
			}
		default:
			cur.WriteRune(r)
			inArg = true
		}
	}
	if quote != 0 {
		return nil, i18n.Error("launch.unclosed_quote_in_arguments")
	}
	if inArg {
		args = append(args, cur.String())
	}
	return args, nil
}

// ShellQuote quotes s for a POSIX shell.
func ShellQuote(s string) string {
	if s == "" {
		return "''"
	}
	if !strings.ContainsAny(s, " \t\n'\"\\$`!#&|;()<>*?[]{}~@") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
