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

Speech recognition and synthesis are provisioned automatically. On first launch, the application downloads only the configured recognition model and configured speech voice into `%APPDATA%\voice-to-text\speech\`. The selected Whisper model is kept loaded by a local, loopback-only `whisper-server.exe`; the selected Piper voice is kept loaded in-process through the Sherpa-ONNX C API. Neither engine is restarted for each utterance. When a language setting changes, the active model is replaced with the newly selected one. Other language models are not loaded in the background. The user does not need to install Whisper, Sherpa-ONNX, or model files manually.

- **Recognition:** whisper.cpp b5907 with automatic runtime selection. CPU systems use the OpenBLAS runtime with the multilingual `base-q5_1` model (~60 MB) for faster short-utterance decoding; compatible NVIDIA GPUs use CUDA 12.4/11.8 and retain the higher-accuracy model (Hungarian: [Pusmogo HU 001](https://huggingface.co/vatsonai/pusmogo-hu-001); English: Whisper large-v3-turbo Q5_0). The selected model is loaded once by a resident local `whisper-server.exe`. Greedy decoding minimizes decoder overhead.
- **Speech synthesis:** Sherpa-ONNX v1.13.8 shared Windows runtime (C API) plus the selected Piper voice. Hungarian uses Berta medium; English uses LibriTTS-R medium. The shared-MT runtime avoids requiring a separately installed Microsoft Visual C++ Redistributable.
- Recognition language and feedback speech language are provisioned independently according to their respective settings.
- Downloads run in the background. Progress and failures are reported in the application log. Assets are cached and reused on later launches.
- Downloads are written to temporary files and promoted only after verification. The Whisper runtime and recognition models are SHA-256 verified. TTS runtime archive is SHA-256 verified; TTS voice archives are checked for the required model, token, and espeak-ng data files after extraction.
- An internet connection is required for initial provisioning and when switching to a language whose assets are not yet cached. NVIDIA systems download the matching CUDA runtime once (approximately 700 MB); other systems download the smaller OpenBLAS CPU runtime. Speech processing itself runs locally and does not send recordings to a cloud service.

Optional environment-variable overrides are available for advanced/development setups:

- `VOICE_TO_TEXT_WHISPER_SERVER` (optional path to `whisper-server.exe`; the legacy `VOICE_TO_TEXT_WHISPER_BIN` name is also accepted but must now point to the server executable)
- `VOICE_TO_TEXT_WHISPER_MODEL_HU`
- `VOICE_TO_TEXT_WHISPER_MODEL_EN`
- `VOICE_TO_TEXT_WHISPER_BACKEND` (`auto` by default; `cpu` forces OpenBLAS CPU, `cuda` requests NVIDIA CUDA when available)
- `VOICE_TO_TEXT_WHISPER_THREADS` (defaults to four threads, matching whisper.cpp's recommended server default)
- `VOICE_TO_TEXT_TTS_DLL` (optional path to `sherpa-onnx-c-api.dll`)
- `VOICE_TO_TEXT_TTS_MODEL_HU`
- `VOICE_TO_TEXT_TTS_MODEL_EN`
- `VOICE_TO_TEXT_TTS_TOKENS_HU`
- `VOICE_TO_TEXT_TTS_TOKENS_EN`
- `VOICE_TO_TEXT_TTS_DATA_HU`
- `VOICE_TO_TEXT_TTS_DATA_EN`

## Current scope

- Wails 3 host and Svelte frontend.
- Native Wails service bindings and named Wails events.
- Settings/macros persistence and import of existing user settings.
- Windows global keyboard/mouse hooks and hold/toggle activation.
- WASAPI capture and playback.
- Local Hungarian/English whisper.cpp transcription.
- Sherpa-ONNX offline speech synthesis.
- Unicode text injection using Windows `SendInput` or the native Interception driver.
- Runtime switching between `SendInput` and Interception, with driver availability detection and a native DLL lookup.
- Activation/deactivation sounds, including user-selected audio.
- Windows CI for frontend validation, Go tests, and executable packaging.

Streaming/partial recognition, updater integration, release packaging, and end-to-end testing against real microphones and target applications remain to be completed.
