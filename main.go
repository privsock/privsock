package main

import (
	"embed"
	"log"

	"privsock/internal/i18n"
	"privsock/internal/store"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	st, err := store.Open()
	if err != nil {
		log.Fatalf("configuration illisible : %v", err)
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
