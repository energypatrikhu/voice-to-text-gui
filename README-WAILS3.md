# Voice To Text — Wails 3

A native Windows desktop application built with Wails 3, Go, and Svelte 5.

## Project layout

- **backend/** — Wails entry point, Go service, Windows input/audio integration, speech asset provisioning, tests, translations, and license notices.
- **backend/cache/** — ignored build-time cache containing fetched Whisper and Interception source/runtime assets. Generated automatically; never committed.
- **frontend/** — SvelteKit application, components, routes, stores, static assets, and Bun/Vite tooling.
- **build/** — Wails configuration, application icon, Windows manifests, and ignored native build output.
- **go.mod / go.sum** — Go module definition at the repository root.

The frontend build is emitted to backend/frontend/dist, where the Wails entry point embeds it. Only translations and third-party license notices are kept under backend/resources.

## Requirements

- Windows 10/11 x64
- Go 1.27.5
- Visual Studio C++ Build Tools with MSVC-targeted Clang, LLD, and the Windows SDK
- Wails 3.1.0 CLI
- Bun
- Microsoft WebView2 Runtime

The native runtime cache uses pinned Windows x64 releases: whisper.cpp Vulkan server v1.9.6 and the Interception v1.0.1 driver installer. The Interception user-mode API is built as an x64 DLL from the exact upstream C source revision required by `winput`; the Go application calls the `winput` package and no longer compiles or calls the C API itself. The DLL, installer, archive, and version marker live under the ignored `backend/cache/` directory and are embedded during the build. Windows runtime preparation needs Visual Studio C++ Build Tools Clang and LLD to build this DLL; the Go application itself no longer requires cgo. No MinGW/GCC toolchain or Vulkan SDK is needed. Vulkan acceleration requires a supported GPU driver; the prebuilt Whisper package also includes runtime-dispatched CPU backends. The x64 Microsoft Visual C++ 2015–2022 Redistributable is required by the prebuilt Whisper binaries.

## Development

From the repository root:

    go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
    Push-Location frontend
    bun install
    Pop-Location
    task dev

The Wails development configuration runs the pinned Whisper and Interception runtime preparation tasks before starting the Go process. Use `task dev` to prepare the runtimes and launch Wails; only the runtime preparation step invokes the MSVC Clang environment, to build the winput-compatible Interception DLL. Direct `wails3 dev` launches do not need cgo. The preparation scripts use fixed release pins and cache verified assets under the ignored `backend/cache/native/windows/amd64` directory. The application embeds the Interception DLL, driver installer, and version marker.

**Pinned versions are the default.** The script always resolves exact release tags and reuses a local archive only when its checksum matches the selected release. The current pins are Whisper v1.9.6 and Interception v1.0.1. You can override either pin for a test build without editing the script:

    $env:WHISPER_VERSION = "v1.9.6"
    $env:INTERCEPTION_VERSION = "v1.0.1"
    task dev

Or pass exact versions directly to the script:

    powershell -NoProfile -ExecutionPolicy Bypass -File scripts/prepare-native-runtime.ps1 -WhisperVersion v1.9.6 -InterceptionVersion v1.0.1

The special `latest` selector is deliberately rejected. The preparation script prints whether a newer stable release exists. The app itself performs no runtime update checks; updating a runtime requires deliberately changing its pin and rebuilding.

To prepare the pinned `winput` Interception runtime, run:

    task prepare-interception-runtime

The task downloads and verifies the exact Interception release archive, extracts the driver installer, resolves the corresponding source commit, builds `interception.dll` from the upstream C source with `INTERCEPTION_EXPORT`, and writes the version marker. Runtime assets are kept in the ignored cache and embedded into the app; no C source is maintained in this repository. The default v1.0.1 archive hash and source commit are pinned in `scripts/prepare-interception-runtime.ps1`. Updating to another release requires an explicit `-Version` and a verified `-Sha256` when upstream does not publish one.

The pinned Interception v1.0.1 and Whisper v1.9.6 archives use direct GitHub release URLs and locally pinned SHA-256 digests, so ordinary builds do not need the GitHub REST API to resolve those assets. The Interception v1.0.1 release does not publish a checksum alongside its archive; its independently recorded SHA-256 is pinned in the preparation script. The Whisper v1.9.6 digest is pinned from the upstream release asset metadata. For custom runtime versions, the script resolves GitHub release metadata and uses its asset digest or `SHA256SUMS.txt`; set `$env:GH_TOKEN` or `$env:GITHUB_TOKEN` to authenticate those API requests. If a custom Interception release has no upstream checksum, supply its verified archive digest using `$env:INTERCEPTION_SHA256` or `-InterceptionSha256`; the script fails closed instead of downloading an unverified archive.

Sherpa-ONNX TTS remains pinned to v1.13.8 because newer 2.x releases changed the Piper VITS espeak-ng data_dir path used by the current voice integration.

The task dev command generates a development resource file using build/windows/wails-dev.manifest (asInvoker) before starting Wails. This prevents Windows error 740 when Wails invokes go run ./backend. It does not change the release manifest. Only the runtime-preparation script uses the Visual Studio C++ Build Tools Clang and LLD toolchain to compile the upstream Interception source into the DLL that `winput` loads. Go tests and the application build run without cgo. To install the Interception driver from development mode, start the terminal elevated.

The Wails development configuration starts the frontend dev server, builds static assets into backend/frontend/dist, and runs the Go application from the repository root.

## Build

From the repository root:

    Push-Location frontend
    bun install
    Pop-Location
    task build

task build builds the frontend, prepares the ignored native runtime cache, generates Windows application resources with build/windows/wails.exe.manifest (requireAdministrator), and writes bin/voice-to-text.exe.

Frontend checks:

    Push-Location frontend
    bun run check
    Pop-Location

Go tests (Windows):

    powershell -NoProfile -ExecutionPolicy Bypass -File scripts/prepare-native-runtime.ps1
    task test

The runtime DLL preparation step requires Visual Studio C++ Build Tools with the **C++ Clang tools**, LLD, and Windows SDK. The required Go version is 1.27.5. The task locates the Visual Studio installation and initializes its x64 developer environment for that one build step. The application itself is pure Go and does not require cgo.

## Interception keyboard output

The Interception keyboard output backend is implemented through [`github.com/rpdg/winput`](https://github.com/rpdg/winput), pinned to an exact upstream commit. The app creates a `winput.Input` with `BackendHID`, wraps the foreground HWND in a `winput.Window`, and uses `WindowInput.Type`, `Press`, and `DesktopInput.PasteByClipboard`. The library owns keyboard-key encoding, character mapping, HID operations, foreground checks, and error handling. The application-side named-key aliases use the library's `winput.Key` type and encoding; there is no separate scan-code implementation. The Interception C source is compiled as a DLL solely because that is the dynamic-library interface expected by winput. The app embeds that DLL plus the command-line driver installer and version marker. Upstream Interception license texts and notices are in `backend/resources/licenses`; the winput MIT license is included there too.

## Speech engines and models

Speech recognition and synthesis assets are provisioned automatically. Models and Sherpa-ONNX runtime files are downloaded into the user's application data directory on first use; they are not stored in the repository.

- **Recognition:** the pinned prebuilt whisper.cpp Windows Vulkan v1.9.6 runtime using the Hungarian fine-tuned Whisper Large-v3 Turbo Q5_0 GGML model. The model URL is pinned to Hugging Face revision `329967f`, has a fixed 574,041,195-byte size and a published SHA-256 prefix, and is verified on first use.
- **GPU acceleration:** the prebuilt Windows runtime includes the GGML Vulkan backend and runtime-dispatched CPU backend variants. Vulkan works with supported NVIDIA, AMD, and Intel GPU drivers; if no Vulkan device is available, GGML can use its CPU backend. No Vulkan SDK is needed on the target machine.
- **Recognition mode:** audio is captured as mono 16 kHz float32 and decoded locally after push-to-talk recording ends. The model stays loaded between recordings. Transcription is not streamed while the user is speaking.
- **Recognition language:** Hungarian, matching the fine-tuned model.
- **Speech synthesis:** Sherpa-ONNX v1.13.8 with Piper voices. The runtime archive is pinned by full SHA-256. Hungarian Berta medium and English LibriTTS-R medium voice archives are pinned to Sherpa-ONNX `tts-models` commit `38ad05bdf8163e31275288d4e9945508d34cbf25` and verified against their full SHA-256 digests before extraction; the extracted cache records the digest too.

The prebuilt Whisper server archive is embedded from the ignored build cache and extracted to the user's application data directory at first launch. The app starts one local Whisper server bound only to 127.0.0.1, keeps the model loaded between recordings, and sends captured WAV audio to its loopback inference endpoint. The Whisper model and pinned Sherpa-ONNX Piper voice assets are downloaded separately at runtime. Once those assets are cached, recognition and synthesis run locally without network access.

## Unicode keyboard output

The standard Windows backend uses UTF-16 KEYEVENTF_UNICODE input. Under Settings > Output, **Type characters** uses the foreground window's active keyboard layout with winput HID scan-code events for Interception, and native Unicode `SendInput` for WinAPI. Hungarian QWERTZ is supported, including Y/Z, Hungarian accented vowels, Shift, and AltGr. Interception uses **Key input delay** for the modifier lead-in and each character's key-down duration, and **Typing delay** for the pause between characters. **Paste text** uses the clipboard and Ctrl+V through the selected backend. Interception typing reports an explicit error when a character is not directly available from the active layout; use Paste text for characters that require dead-key composition or are not present on that layout.

## Current scope

- Wails 3 host and Svelte frontend.
- Native Wails service bindings and named Wails events.
- Settings/macros persistence and import of existing user settings.
- Windows global keyboard/mouse hooks and hold/toggle activation.
- WASAPI audio capture and playback.
- Offline Hungarian Whisper transcription with Vulkan acceleration and CPU fallback.
- Sherpa-ONNX Piper speech synthesis with Hungarian and English voices.
- Unicode text injection using Windows SendInput or strict Interception scan-code output.
- Activation/deactivation sounds, including user-selected audio.
- Windows CI for frontend validation, Go tests, and executable packaging.

Streaming/partial recognition, application self-updating, release packaging, and end-to-end testing against real microphones and target applications remain to be completed. Native runtime update checks run only during build/runtime preparation and never inside the app.
