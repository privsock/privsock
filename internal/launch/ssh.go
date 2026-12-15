package launch

import (
	"fmt"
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

	if terminalTpl != "" {
		parts, err := SplitArgs(terminalTpl)
		if err != nil {
			return err
		}
		var argv []string
		for _, p := range parts {
			if p == "{ssh}" {
				argv = append(argv, sshArgv...)
			} else {
				argv = append(argv, strings.ReplaceAll(p, "{title}", title))
			}
		}
		if len(argv) == 0 {
			return i18n.Error("launch.empty_terminal_command")
		}
		return exec.Command(argv[0], argv[1:]...).Start()
	}

	switch runtime.GOOS {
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
		return exec.Command("osascript", "-e", script).Start()

	case "windows":
		if wt, err := exec.LookPath("wt.exe"); err == nil {
			return exec.Command(wt, append([]string{"new-tab", "--title", title}, sshArgv...)...).Start()
		}
		// The empty argument is the window title expected by "start" (Go renders it as "").
		return exec.Command("cmd.exe", append([]string{"/c", "start", ""}, sshArgv...)...).Start()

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
			if p, err := exec.LookPath(t.bin); err == nil {
				return exec.Command(p, append(t.args, sshArgv...)...).Start()
			}
		}
		return i18n.Error("launch.no_terminal_emulator_found")
	}
}

// OpenWithSystem opens a file with its default application (e.g. a .rdp file).
func OpenWithSystem(path string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", path).Start()
	case "windows":
		return exec.Command("mstsc.exe", path).Start()
	default:
		return exec.Command("xdg-open", path).Start()
	}
}
