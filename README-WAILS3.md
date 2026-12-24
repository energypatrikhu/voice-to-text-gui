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
- Administrator approval for the packaged application and for installing the separate virtual HID driver
- The official libvirtualhid Windows AMD64 driver package and an activated machine license when Virtual HID output is enabled
- CMake 3.24+, Git, and Visual Studio C++ build tools for the native Virtual HID bridge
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
task virtualhid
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

## Virtual HID keyboard output

The optional Virtual HID mode uses the MIT-licensed public client library from
[LizardByte/libvirtualhid](https://github.com/LizardByte/libvirtualhid), pinned
to commit `717d7cda19aba22a665ef76bff435206636529c7`. A small C++ C-ABI bridge is built as
`libvirtualhid-bridge.dll` and embedded in the application. The Go backend
sends key transitions using the existing Hungarian scan-code map. It
deliberately does not call `Keyboard::type_text`, because the upstream
Windows implementation routes that API through Win32 Unicode injection. It
also rejects unsupported scan codes and refuses the upstream Win32 keyboard
fallback: Virtual HID mode never silently switches to `SendInput`.

The official libvirtualhid Windows driver package must be installed separately
and its machine license activated. The upstream Windows driver, broker, and
generated installer are covered by LizardByte's source-available license and
are **not bundled or redistributed** by this project. The upstream package's
license and activation terms therefore apply to users who enable this mode.
The client library and its MIT notices are embedded in the application and
written to `%APPDATA%\voice-to-text\licenses\libvirtualhid` when Virtual HID
is enabled.

Run `task virtualhid` to build the bridge on Windows. The Wails dev and release
build tasks invoke it automatically. The CI workflow builds and embeds the
same pinned bridge.

## Speech engines and models

Speech recognition and synthesis are provisioned automatically. The application downloads the Hungarian Whisper model on first launch and the selected feedback voice as needed. No Python environment, external server, or separate speech worker is required.

- **Recognition:** whisper.cpp v1.9.5 with the Hungarian fine-tuned Whisper Large-v3 Turbo Q5_0 GGML model (approximately 547 MiB). The model is optimized for Hungarian transcription and uses the whisper.cpp native C API through a small in-process Windows DLL.
- **GPU acceleration:** the Windows native runtime is built with the GGML Vulkan backend. Vulkan is cross-vendor and can use supported NVIDIA, AMD, and Intel GPUs without a separate CUDA or cuDNN installation. The app detects available Vulkan devices when the recognizer is initialized. If Vulkan is unavailable, the driver is missing, or GPU initialization fails, recognition falls back to the CPU backend. CPU backend variants are built for runtime CPU feature selection rather than requiring the build machine's instruction set.
- **Recognition mode:** audio is captured as mono 16 kHz float32 and decoded locally after push-to-talk recording ends. The model stays loaded between recordings. Transcription is not streamed while the user is speaking.
- **Language:** recognition is fixed to Hungarian because this fine-tuned model is trained specifically for Hungarian. The app's interface language and Piper speech-synthesis language remain independent settings.
- **Speech synthesis:** Sherpa-ONNX v1.13.8 CPU runtime plus the selected Piper voice. Hungarian uses Berta medium; English uses LibriTTS-R medium.
- Model downloads are SHA-256 prefix-verified and cached under %APPDATA%\\voice-to-text\\speech\\; the native Whisper runtime ZIP is bundled in the application and extracted automatically. Once the model is cached, recognition runs locally without network access.

The Whisper runtime is built for Windows x64 from the pinned whisper.cpp v1.9.5 source with Vulkan enabled. The native runtime package includes the CPU and Vulkan GGML backends, so an unavailable Vulkan driver does not prevent CPU operation.

## Unicode keyboard output

Without Interception, text is injected as UTF-16 KEYEVENTF_UNICODE input in a single SendInput batch when typing animation is disabled. This matches the native Windows path used by the original Electron Keysender backend. With Interception enabled, characters supported by the active layout use the original scan-code mapping; contiguous characters outside that mapping (for example Cyrillic or emoji) use the Windows Unicode input path instead of failing at the first unmappable character.


## Current scope

- Wails 3 host and Svelte frontend.
- Native Wails service bindings and named Wails events.
- Settings/macros persistence and import of existing user settings.
- Windows global keyboard/mouse hooks and hold/toggle activation.
- WASAPI capture and playback.
- Local Hungarian Whisper Large-v3 Turbo transcription with Vulkan GPU acceleration and CPU fallback.
- whisper.cpp offline speech recognition and Sherpa-ONNX Piper synthesis.
- Unicode text injection using UTF-16 Windows SendInput, optional Interception scan-code output, and strict libvirtualhid VHF keyboard output when selected.
- Runtime switching between `SendInput`, Interception, and optional libvirtualhid virtual HID output, with driver/license failure reporting and no Win32 fallback in Virtual HID mode.
- Activation/deactivation sounds, including user-selected audio.
- Windows CI for frontend validation, Go tests, and executable packaging.

Streaming/partial recognition, updater integration, release packaging, and end-to-end testing against real microphones and target applications remain to be completed.
