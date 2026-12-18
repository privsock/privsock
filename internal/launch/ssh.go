package launch

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/netproxy"
)

// SSHGatewayPort is the port of the PAM SSH proxy.
const SSHGatewayPort = 22

// SSHGatewayFallbackPort: the PAM SSH proxy also answers on 443, for networks
// and proxies that only let HTTPS out (tried when 22 does not answer).
const SSHGatewayFallbackPort = 443

// SSHConnectionUser builds the PAM SSH connection user-part, following the
// public gateway syntax (same as the SDK ssh service):
//
//	<user>#<subdomain>@[<target_user>@]<target_address>[:port][#<network>]
func SSHConnectionUser(user, subdomain, targetUser, address string, port int, network string) string {
	target := address
	if port > 0 && port != 22 {
		target += ":" + strconv.Itoa(port)
	}
	if network != "" {
		target += "#" + network
	}
	if targetUser != "" {
		return fmt.Sprintf("%s#%s@%s@%s", user, subdomain, targetUser, target)
	}
	return fmt.Sprintf("%s#%s@%s", user, subdomain, target)
}

// SSHGateway is the PAM SSH proxy host for the tenant.
func SSHGateway(subdomain, platformDomain string) string {
	return fmt.Sprintf("%s.ssh.%s", subdomain, platformDomain)
}

// keyFileTTL is how long the MFA caching key stays on disk for external
// terminals: long enough for ssh to read it, short enough to limit exposure.
const keyFileTTL = 2 * time.Minute

// LaunchExternalSSH opens the system terminal running OpenSSH with the PAM
// MFA caching key. terminalTpl is an optional custom command where "{ssh}"
// expands to the ssh argv. port: the gateway's (SSHGatewayPort, or the
// fallback found).
func LaunchExternalSSH(sshPath, terminalTpl, title, key, connUser, gateway string, port int) error {
	keyPath, err := WriteSecretFile("pam_ssh_key_*", key, keyFileTTL)
	if err != nil {
		return err
	}
	if sshPath == "" {
		sshPath = "ssh"
	}
	sshArgv := []string{sshPath, "-i", keyPath, "-o", "IdentitiesOnly=yes", "-p", strconv.Itoa(port)}
	// Through the network proxy when one applies (the application's relay:
	// the terminal's session needs the application running).
	if pc := netproxy.OpenSSHProxyCommand(gateway, port); pc != "" {
		sshArgv = append(sshArgv, "-o", "ProxyCommand="+pc)
	}
	sshArgv = append(sshArgv, connUser+"@"+gateway)

	argv, err := terminalCommand(runtime.GOOS, exec.LookPath, terminalTpl, title, sshArgv)
	if err == nil {
		err = startDetached(exec.Command(argv[0], argv[1:]...))
	}
	if err != nil {
		os.Remove(keyPath) // no ssh will read it
	}
	return err
}

// terminalCommand is the command opening a terminal that runs sshArgv: the
// custom template when set, else the system's terminal (goos, lookPath finds
// the programs).
func terminalCommand(goos string, lookPath func(string) (string, error), terminalTpl, title string, sshArgv []string) ([]string, error) {
	if terminalTpl != "" {
		parts, err := SplitArgs(terminalTpl)
		if err != nil {
			return nil, err
		}
		var argv []string
		hasSSH := false
		for _, p := range parts {
			if p == "{ssh}" {
				argv = append(argv, sshArgv...)
				hasSSH = true
			} else {
				argv = append(argv, strings.ReplaceAll(p, "{title}", title))
			}
		}
		if len(argv) == 0 {
			return nil, i18n.Error("launch.empty_terminal_command")
		}
		if !hasSSH {
			// The terminal would open without ssh.
			return nil, i18n.Error("launch.terminal_command_without_ssh")
		}
		return argv, nil
	}

	switch goos {
	case "darwin":
		quoted := make([]string, len(sshArgv))
		for i, a := range sshArgv {
			quoted[i] = ShellQuote(a)
		}
		line := strings.Join(quoted, " ")
		script := fmt.Sprintf(`tell application "Terminal"
	activate
	do script "%s"
end tell`, strings.ReplaceAll(strings.ReplaceAll(line, `\`, `\\`), `"`, `\"`))
		return []string{"osascript", "-e", script}, nil

	case "windows":
		if wt, err := lookPath("wt.exe"); err == nil {
			// wt.exe splits its whole command line into commands at each ";"
			// (the title's, the ssh arguments'): "\;" is a literal one.
			argv := []string{wt, "new-tab", "--title", wtEscape(title)}
			for _, a := range sshArgv {
				argv = append(argv, wtEscape(a))
			}
			return argv, nil
		}
		// The empty argument is the window title expected by "start" (Go renders it as "").
		return append([]string{"cmd.exe", "/c", "start", ""}, sshArgv...), nil

	default:
		terminals := []struct {
			bin  string
			args []string
		}{
			{"x-terminal-emulator", []string{"-e"}},
			{"gnome-terminal", []string{"--title", title, "--"}},
			{"konsole", []string{"-e"}},
			{"xfce4-terminal", []string{"--title", title, "-x"}},
			{"kitty", []string{"--title", title}},
			{"alacritty", []string{"--title", title, "-e"}},
			{"wezterm", []string{"start", "--"}},
			{"tilix", []string{"-e"}},
			{"xterm", []string{"-T", title, "-e"}},
		}
		for _, t := range terminals {
			if p, err := lookPath(t.bin); err == nil {
				return append(append([]string{p}, t.args...), sshArgv...), nil
			}
		}
		return nil, i18n.Error("launch.no_terminal_emulator_found")
	}
}

// wtEscape escapes the command separator of wt.exe.
func wtEscape(s string) string {
	return strings.ReplaceAll(s, ";", `\;`)
}
