# Voice To Text — Wails 3

A native Windows desktop application built with Wails 3, Go, and Svelte 5.

## Project layout

- `backend/` — Wails entry point, Go service, Windows input/audio integration, speech asset provisioning, tests, and embedded runtime resources.
- `frontend/` — SvelteKit application, components, routes, stores, static assets, and Bun/Vite tooling.
- `build/` — Wails configuration, application icon, and Windows manifests.
- `go.mod` / `go.sum` — Go module definition at the repository root.

The frontend build is emitted to `backend/frontend/dist`, where the Wails entry point embeds it. Bundled native resources and translations live in `backend/resources`.

## Requirements

- Windows 10/11 x64
- Administrator approval for the packaged application (required by the configured Interception driver integration)
- Go 1.26+
- Wails 3.1.0 CLI
- Bun
- Microsoft WebView2 Runtime

## Development

From the repository root:

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
Push-Location frontend
bun install
Pop-Location
task dev
```

The `task dev` command generates a development resource file using `build/windows/wails-dev.manifest` (`asInvoker`) before starting Wails. This prevents Windows error 740 when Wails invokes `go run ./backend`. It does not change the release manifest. To test Interception from development mode, start the terminal itself elevated.

The Wails development configuration runs frontend commands with `frontend/` as the working directory, builds static assets into `backend/frontend/dist`, and runs the Go application from the repository root.

To run Wails dev without Task, first generate the icon and the development resource file:

```powershell
wails3 generate icons -input build/appicon.png -windowsfilename build/windows/icon.ico -macfilename ""
wails3 generate syso -arch amd64 -icon build/windows/icon.ico -manifest build/windows/wails-dev.manifest -out backend/wails_windows_amd64.syso
wails3 dev -config ./build/config.yml -port 9245
```

## Build

From the repository root:

```powershell
Push-Location frontend
bun install
bun run build:frontend
Pop-Location
wails3 generate icons -input build/appicon.png -windowsfilename build/windows/icon.ico -macfilename ""
wails3 generate syso -arch amd64 -icon build/windows/icon.ico -manifest build/windows/wails.exe.manifest -out backend/wails_windows_amd64.syso
New-Item -ItemType Directory -Force bin | Out-Null
go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui" -o bin/voice-to-text.exe ./backend
```

The packaged executable uses `build/windows/wails.exe.manifest` (`requireAdministrator`). The dev task replaces the generated resource file with the non-elevating dev manifest; running `task build` regenerates it with the release manifest.

Or run `task install` once, followed by `task build` on Windows.

Frontend checks:

```powershell
Push-Location frontend
bun run check
Pop-Location
```

Go tests:

```powershell
go test ./...
```

## Interception keyboard output

The x64 `interception.dll` runtime is embedded directly in `voice-to-text.exe`. No separate DLL needs to be copied or distributed. When the Interception backend is enabled, the application extracts its embedded copy to `%APPDATA%\voice-to-text\runtime\interception.dll` because the native Interception library requires a filesystem path. The extracted file is managed automatically.

The Interception driver itself is a separate Windows kernel driver and must already be installed in Windows; bundling the user-mode DLL does not install or replace that driver. The settings page enables the Interception option only when `keyboard.sys` and `mouse.sys` are present in `%SystemRoot%\System32\drivers`. Otherwise the application uses the built-in `SendInput` backend.

## Speech engines and models

Speech recognition and synthesis are provisioned automatically. The application downloads the Hungarian-conditioned Nemotron 3.5 recognition model and the configured feedback voice into `%APPDATA%\voice-to-text\speech\`. The Sherpa-ONNX recognizer and model remain loaded for the lifetime of the app. Each recording is decoded locally through Sherpa-ONNX's streaming C API after capture ends; every stream is explicitly assigned `hu-HU`, including after detected pauses. Speech synthesis uses the same Sherpa-ONNX runtime with the selected Piper voice.

- **Recognition:** NVIDIA Nemotron 3.5 ASR Streaming 0.6B INT8, 1120 ms model variant (approximately 454 MiB compressed). The stream language is fixed to Hungarian (`hu-HU`); automatic language detection is not used.
- **Hungarian accuracy note:** NVIDIA classifies Hungarian as a broad-coverage locale and reports higher error rates than for its transcription-ready locales. The 1120 ms variant is chosen because the model documentation reports higher accuracy with larger chunks. Real-world accuracy and CPU speed still need testing on the target machine.
- **Execution:** Sherpa-ONNX v1.13.8 shared Windows runtime, CPU provider, with a configurable internal worker-thread count. No CUDA or dedicated GPU is required.
- **Speech synthesis:** The same Sherpa-ONNX runtime plus the selected Piper voice. Hungarian uses Berta medium; English uses LibriTTS-R medium.
- Downloads are SHA-256 verified, report progress in the application log, and are cached for later launches. The recognizer remains resident between recordings.
- First launch requires internet access to download the model. Once cached, recognition and synthesis run locally without network access.

## Current scope

- Wails 3 host and Svelte frontend.
- Native Wails service bindings and named Wails events.
- Settings/macros persistence and import of existing user settings.
- Windows global keyboard/mouse hooks and hold/toggle activation.
- WASAPI capture and playback.
- Local multilingual Sherpa-ONNX Omnilingual CTC transcription.
- Sherpa-ONNX offline speech recognition and synthesis.
- Unicode text injection using Windows `SendInput` or the native Interception driver.
- Runtime switching between `SendInput` and Interception, with driver availability detection and a native DLL lookup.
- Activation/deactivation sounds, including user-selected audio.
- Windows CI for frontend validation, Go tests, and executable packaging.

Streaming/partial recognition, updater integration, release packaging, and end-to-end testing against real microphones and target applications remain to be completed.
