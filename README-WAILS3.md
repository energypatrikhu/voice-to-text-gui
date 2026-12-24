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

Speech recognition and synthesis are provisioned automatically. The application downloads the Rumble-2-Flash multilingual INT8 model and the selected feedback voice into %APPDATA%\voice-to-text\speech\. No Python environment or manual model installation is required.

- **Recognition:** Sherpa-ONNX v2.0.4 with Rumble-2-Flash 0.5B INT8 (approximately 534 MiB compressed / 618 MiB unpacked), supporting 45 languages including Hungarian. This runtime includes the Rumble-specific Qwen3-ASR tokenizer and default `<digits><nofiller><verbatim>` control-prompt fixes. The application's language selector is passed to the recognizer on every recording (Hungarian or English); automatic detection is retained only when no supported language is selected. Rumble-2-Flash uses the Qwen3-ASR architecture and is Apache-2.0 licensed.
- **Execution:** CPU is always available. The ASR runtime is installed separately from TTS at `speech/sherpa-runtime-asr-mt`; Piper TTS deliberately remains on Sherpa-ONNX v1.13.8 because the newer runtime deprecated its existing VITS `espeak-ng-data` configuration path. When an NVIDIA display driver is detected, the application can provision the matching Sherpa-ONNX v2.0.4 CUDA provider runtime (approximately 579 MiB compressed). The separate NVIDIA CUDA 12.8+ and cuDNN 9.x dependency DLLs must also be present; the app searches `PATH`, `CUDA_PATH`, `CUDNN_PATH`, and standard per-user NVIDIA Python-package locations, then preloads and validates them before calling Sherpa. If any dependency is missing, CUDA is skipped and CPU recognition starts instead. The app does not currently download the separate CUDA/cuDNN dependency bundles. CUDA is NVIDIA-only; AMD and Intel GPUs use CPU. ONNX Runtime can still run individual unsupported operators on CPU.
- **Recognition mode:** Rumble-2-Flash is an offline model, not a streaming recognizer. Audio is captured while push-to-talk is active and the complete recording is decoded locally after capture ends. The application does not simulate streaming by repeatedly decoding the growing recording.
- **Speech synthesis:** Sherpa-ONNX CPU runtime plus the selected Piper voice. Hungarian uses Berta medium; English uses LibriTTS-R medium.
- Downloads are SHA-256 verified, report progress in the application log, and are cached for later launches. The recognizer remains resident between recordings.
- First launch requires internet access to download the model and the applicable runtime. Once cached, recognition and synthesis run locally without network access.

## Unicode keyboard output

Without Interception, text is injected as UTF-16 KEYEVENTF_UNICODE input in a single SendInput batch when typing animation is disabled. This matches the native Windows path used by the original Electron Keysender backend. With Interception enabled, characters supported by the active layout use the original scan-code mapping; contiguous characters outside that mapping (for example Cyrillic or emoji) use the Windows Unicode input path instead of failing at the first unmappable character.


## Current scope

- Wails 3 host and Svelte frontend.
- Native Wails service bindings and named Wails events.
- Settings/macros persistence and import of existing user settings.
- Windows global keyboard/mouse hooks and hold/toggle activation.
- WASAPI capture and playback.
- Local multilingual Sherpa-ONNX Rumble-2-Flash transcription with per-recording language selection.
- Sherpa-ONNX offline speech recognition and synthesis.
- Unicode text injection using UTF-16 Windows SendInput with Interception scan-code output and Unicode fallback.
- Runtime switching between `SendInput` and Interception, with driver availability detection and a native DLL lookup.
- Activation/deactivation sounds, including user-selected audio.
- Windows CI for frontend validation, Go tests, and executable packaging.

Streaming/partial recognition, updater integration, release packaging, and end-to-end testing against real microphones and target applications remain to be completed.
