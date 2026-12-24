package main

import (
	"embed"
	"log"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	desktop := NewDesktopService()

	staticAssets := application.AssetFileServerFS(assets)
	assetHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__local_audio" {
			desktop.ServeCustomAudio(w, r)
			return
		}
		staticAssets.ServeHTTP(w, r)
	})

	app := application.New(application.Options{
		Name:        "Voice To Text",
		Description: "System-wide Hungarian and English speech-to-text",
		Services: []application.Service{
			application.NewService(desktop),
		},
		Assets: application.AssetOptions{
			Handler: assetHandler,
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
