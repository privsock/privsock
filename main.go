package main

import (
	"embed"
	"log"
	"os"

	"privsock/internal/i18n"
	"privsock/internal/store"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	st, err := store.Open()
	if err != nil {
		// A corrupted config.json: tell the user where it is and why it
		// cannot be read (not only on the standard error, unseen when the
		// application starts from Finder or Explorer), then exit.
		path, _ := store.ConfigPath()
		log.Printf("unreadable configuration %s: %v", path, err)
		i18n.Set(i18n.Resolve(""))
		showFatalError(i18n.T("app.config_unreadable_title"), i18n.Tf("app.config_unreadable", path, err))
		os.Exit(1)
	}
	dataDir, err := store.Dir()
	if err != nil {
		log.Fatal(err)
	}
	app := NewApp(st, dataDir)
	about := i18n.Tf("app.rdp_ssh_connections_through", Version) + "\n\n" + Copyright + "\n" + i18n.T("app.license_notice")
	if err := runDesktop(app, about); err != nil {
		log.Fatal(err)
	}
}
