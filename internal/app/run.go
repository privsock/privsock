package app

import (
	"fmt"
	"log"

	"privsock/internal/i18n"
	"privsock/internal/store"
)

// Run starts the application with the embedded resources and returns when it
// quits (the main package's only job).
func Run(res Resources) error {
	resources = res
	st, err := store.Open()
	if err != nil {
		// A corrupted config.json: tell the user where it is and why it
		// cannot be read (not only on the standard error, unseen when the
		// application starts from Finder or Explorer).
		path, _ := store.ConfigPath()
		log.Printf("unreadable configuration %s: %v", path, err)
		i18n.Set(i18n.Resolve(""))
		showFatalError(i18n.T("app.config_unreadable_title"), i18n.Tf("app.config_unreadable", path, err))
		return fmt.Errorf("unreadable configuration %s: %w", path, err)
	}
	dataDir, err := store.Dir()
	if err != nil {
		return err
	}
	startNetwork()
	core := NewApp(st, dataDir)
	about := i18n.Tf("app.rdp_ssh_connections_through", Version) + "\n\n" + Copyright + "\n" + i18n.T("app.license_notice")
	return runDesktop(core, about)
}
