// Privilege Socket (privsock): connection manager backed by the PAM access
// gateway. The application lives in internal/app; this package only embeds
// the built interface and the icons, then runs it.
package main

import (
	"embed"
	"io/fs"
	"log"

	"privsock/internal/app"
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
	dist, err := fs.Sub(frontend, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	if err := app.Run(app.Resources{Frontend: dist, AppIcon: appIcon, TrayIcon: trayIcon, TrayTemplateIcon: trayTemplateIcon}); err != nil {
		log.Fatal(err)
	}
}
