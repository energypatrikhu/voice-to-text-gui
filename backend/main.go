package main

import (
	"embed"
	"log"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
)

//go:embed all:frontend/dist
var assets embed.FS

var appVersion = "dev"

func main() {
	if runUpdateHelperMode() {
		return
	}
	cleanupPreviousUpdateArtifacts()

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

	var releaseProvider *configurableGitHubProvider
	updaterEnabled := isReleaseVersion(appVersion)
	if updaterEnabled {
		releaseProvider = newConfigurableGitHubProvider("energypatrikhu/voice-to-text-gui", "SHA256SUMS")
		if err := app.Updater.Init(updater.Config{
			CurrentVersion: appVersion,
			Providers:      []updater.Provider{releaseProvider},
			Window:         updater.WindowNone,
		}); err != nil {
			log.Fatal(err)
		}
	}

	desktop.SetApplication(app, releaseProvider, updaterEnabled)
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
