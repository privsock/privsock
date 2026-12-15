// Privilege Socket (privsock): connection manager backed by the PAM access
// gateway. The application lives in internal/app; this package only embeds
// the built interface and the icons, then runs it.
package main

import (
	"embed"
	"io/fs"
	"log"
	"os"

	"privsock/internal/app"
	"privsock/internal/netproxy"
)

var (
	//go:embed all:frontend/dist
	frontend embed.FS
	//go:embed build/appicon.png
	appIcon []byte
	//go:embed build/tray.png
	trayIcon []byte
	//go:embed build/tray-template.png
	trayTemplateIcon []byte
)

func main() {
	// OpenSSH's ProxyCommand through the network proxy: a tunnel, not the application.
	if len(os.Args) > 1 && os.Args[1] == netproxy.ConnectFlag {
		os.Exit(netproxy.RunConnect(os.Args[2:]))
	}
	dist, err := fs.Sub(frontend, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	if err := app.Run(app.Resources{Frontend: dist, AppIcon: appIcon, TrayIcon: trayIcon, TrayTemplateIcon: trayTemplateIcon}); err != nil {
		log.Fatal(err)
	}
}
