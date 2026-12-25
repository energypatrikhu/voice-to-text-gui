package main

import (
	"embed"
	"log"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

//go:embed all:frontend/dist
var assets embed.FS

var appVersion = "1.4.13"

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

	githubProvider, err := github.New(github.Config{
		Repository:    "energypatrikhu/voice-to-text-gui",
		Prerelease:    boolValue(nestedMap(desktop.configSnapshot(), "update")["allowPrerelease"]),
		ChecksumAsset: "SHA256SUMS",
	})
	if err != nil {
		log.Fatal(err)
	}
	if err := app.Updater.Init(updater.Config{
		CurrentVersion: appVersion,
		Providers:      []updater.Provider{githubProvider},
	}); err != nil {
		log.Fatal(err)
	}

	desktop.SetApplication(app)
	app.OnShutdown(desktop.Close)

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Voice To Text",
		Width:     1280,
		Height:    720,
		MinWidth:  720,
		MinHeight: 520,
		URL:       "/",
		DefaultContextMenuDisabled: true,
		KeyBindings: map[string]func(application.Window){
			"alt+left":  func(application.Window) {},
			"alt+right": func(application.Window) {},
		},
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
