package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"

	"pam-desktop-manager/internal/store"

	"pam-desktop-manager/internal/i18n"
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
	viewer, detached := viewerFromEnv()
	if detached {
		runViewer(app, viewer)
		return
	}

	err = wails.Run(&options.App{
		Title:     "PAM Desktop Manager",
		Width:     1360,
		Height:    840,
		MinWidth:  980,
		MinHeight: 620,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 24, G: 26, B: 31, A: 1},
		// Files dropped from the system (RDP exchange folder, SFTP upload).
		// The web view keeps its own drag and drop for the panes.
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true},
		OnStartup:   app.startup,
		OnShutdown:  app.shutdown,
		Bind: []interface{}{
			app,
			viewer,
		},
		Mac: &mac.Options{
			TitleBar: mac.TitleBarHiddenInset(),
			About: &mac.AboutInfo{
				Title:   "PAM Desktop Manager",
				Message: i18n.Tf("app.rdp_ssh_connections_through", Version) + "\n\n" + Copyright + "\n" + i18n.T("app.license_notice"),
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}

// runViewer opens a detached RDP window: a second process showing a session
// that keeps running in the main application.
func runViewer(app *App, viewer *Viewer) {
	w, h := viewer.info.Width, viewer.info.Height
	if w < 640 || h < 400 {
		w, h = 1280, 800
	}
	err := wails.Run(&options.App{
		Title:            viewer.info.Title + " — PAM Desktop Manager",
		Width:            w,
		Height:           h + 36, // viewer toolbar
		MinWidth:         480,
		MinHeight:        320,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 20, G: 22, B: 27, A: 1},
		DragAndDrop:      &options.DragAndDrop{EnableFileDrop: true},
		OnStartup:        app.startup,
		Bind:             []interface{}{app, viewer},
	})
	if err != nil {
		log.Fatal(err)
	}
}
