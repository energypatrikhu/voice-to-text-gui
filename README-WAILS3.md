# Voice To Text — Wails 3

A native Windows desktop application built with Wails 3, Go, and Svelte 5.

## Project layout

- `backend/` — Wails entry point, Go service, Windows input/audio integration, speech asset provisioning, tests, and embedded runtime resources.
- `frontend/` — SvelteKit application, components, routes, stores, static assets, and Bun/Vite tooling.
- `build/` — Wails configuration, application icon, and Windows manifest.
- `go.mod` / `go.sum` — Go module definition at the repository root.

The frontend build is emitted to `backend/frontend/dist`, where the Wails entry point embeds it. Bundled native resources and translations live in `backend/resources`.

## Requirements

- Windows 10/11 x64
- Administrator approval at startup
- Go 1.26+
- .NET 10 SDK (build-time only; end users do not install .NET)
- Wails 3.1.0 CLI
- Bun
- Microsoft WebView2 Runtime

## Development

From the repository root:

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
git submodule update --init --recursive
dotnet publish backend/parakeet-worker/Parakeet.Worker.csproj -c Release -r win-x64 --self-contained true -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true -o backend/resources/native/windows/amd64/parakeet-worker
Compress-Archive -Path "backend/resources/native/windows/amd64/parakeet-worker/*" -DestinationPath "backend/resources/native/windows/amd64/parakeet-worker.zip" -Force
Push-Location frontend
bun install
Pop-Location
wails3 dev -config ./build/config.yml -port 9245
```

The Wails development configuration runs frontend commands with `frontend/` as the working directory, builds static assets into `backend/frontend/dist`, and runs the Go application from the repository root.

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

Or run `task install` once, followed by `task build` on Windows. The build task initializes the Parakeet submodule and publishes its self-contained worker automatically.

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

Speech recognition and synthesis are provisioned automatically. The application downloads only the multilingual Parakeet recognition model and the configured feedback voice into `%APPDATA%\\voice-to-text\\speech\\`. The Parakeet worker and model remain loaded for the lifetime of the app, avoiding a cold model load on every recording. Speech synthesis remains Sherpa-ONNX with the selected Piper voice.

- **Recognition:** NVIDIA Parakeet TDT 0.6B v3, multilingual checkpoint (~2.51 GB), supporting Hungarian and English. Inference uses the pure-C# ParakeetSharp implementation in the pinned `backend/parakeet` submodule. It has no CUDA, Python, ONNX Runtime, BLAS, or native inference dependency. CPU inference is used on all machines, with SIMD optimizations and portable fallbacks. GPU acceleration is not implemented.
- **Speech synthesis:** Sherpa-ONNX v1.13.8 shared Windows runtime (C API) plus the selected Piper voice. Hungarian uses Berta medium; English uses LibriTTS-R medium.
- The multilingual model handles Hungarian and English without separate recognition checkpoints. Custom recognition prompt words are not supported by ParakeetSharp.
- Downloads resume after interruption, report progress in the application log, and are cached for later launches. The selected model is loaded once and kept resident.
- The model is approximately 2.51 GB; allow sufficient disk space and several GB of available RAM. First launch requires internet access to download the model. Once cached, transcription runs entirely locally without network access.
- The Windows executable embeds a self-contained .NET 10 worker, so end users do not need .NET installed. Developers must initialize the submodule and publish the worker before building the Go application:

```powershell
git submodule update --init --recursive
dotnet publish backend/parakeet-worker/Parakeet.Worker.csproj -c Release -r win-x64 --self-contained true -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true -o backend/resources/native/windows/amd64/parakeet-worker
Compress-Archive -Path "backend/resources/native/windows/amd64/parakeet-worker/*" -DestinationPath "backend/resources/native/windows/amd64/parakeet-worker.zip" -Force
```

The Windows CI performs these steps automatically and embeds the generated worker ZIP into the application executable. The checked-in ZIP is a build placeholder; do not make a local production build without generating it first.

## Current scope

- Wails 3 host and Svelte frontend.
- Native Wails service bindings and named Wails events.
- Settings/macros persistence and import of existing user settings.
- Windows global keyboard/mouse hooks and hold/toggle activation.
- WASAPI capture and playback.
- Local Hungarian/English Parakeet TDT v3 transcription.
- Sherpa-ONNX offline speech synthesis.
- Unicode text injection using Windows `SendInput` or the native Interception driver.
- Runtime switching between `SendInput` and Interception, with driver availability detection and a native DLL lookup.
- Activation/deactivation sounds, including user-selected audio.
- Windows CI for frontend validation, Go tests, and executable packaging.

Streaming/partial recognition, updater integration, release packaging, and end-to-end testing against real microphones and target applications remain to be completed.
