package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"

	"sia-desktop-manager/internal/store"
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

	err = wails.Run(&options.App{
		Title:     "SIA Desktop Manager",
		Width:     1360,
		Height:    840,
		MinWidth:  980,
		MinHeight: 620,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 24, G: 26, B: 31, A: 1},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind: []interface{}{
			app,
		},
		Mac: &mac.Options{
			TitleBar: mac.TitleBarHiddenInset(),
			About: &mac.AboutInfo{
				Title:   "SIA Desktop Manager",
				Message: "Connexions RDP / SSH via CyberArk Secure Infrastructure Access\nVersion " + Version,
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
