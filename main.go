package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	desktop := NewDesktopService()

	app := application.New(application.Options{
		Name:        "Voice To Text",
		Description: "System-wide Hungarian and English speech-to-text",
		Services: []application.Service{
			application.NewService(desktop),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})

	desktop.SetApplication(app)
	app.OnShutdown(desktop.Close)

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Voice To Text",
		Width:     1100,
		Height:    760,
		MinWidth:  720,
		MinHeight: 520,
		URL:       "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
