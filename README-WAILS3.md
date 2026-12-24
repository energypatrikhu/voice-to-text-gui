# Voice To Text — Wails 3

A native Windows desktop application built with Wails 3, Go, and Svelte 5.

## Project layout

- **backend/** — Wails entry point, Go service, Windows input/audio integration, speech asset provisioning, tests, translations, and license notices.
- **backend/cache/** — ignored build-time cache containing the fetched Interception DLL and compiled Whisper runtime. Generated automatically; never committed.
- **frontend/** — SvelteKit application, components, routes, stores, static assets, and Bun/Vite tooling.
- **native/whisper/** — small C++ wrapper and pinned CMake build for whisper.cpp.
- **build/** — Wails configuration, application icon, Windows manifests, and ignored native build output.
- **go.mod / go.sum** — Go module definition at the repository root.

The frontend build is emitted to backend/frontend/dist, where the Wails entry point embeds it. Only translations and third-party license notices are kept under backend/resources.

## Requirements

- Windows 10/11 x64
- Go 1.26+
- Wails 3.1.0 CLI
- Bun
- CMake 3.24+, Git, and Ninja
- Visual Studio 2022 C++ Build Tools (MSVC x64)
- Vulkan SDK (used to build the optional Vulkan backend; the app retains a CPU fallback)
- Microsoft WebView2 Runtime

The native runtime cache is built on demand. A first development or release build needs the C++ toolchain and Vulkan SDK; later builds reuse the verified files under backend/cache/.

## Development

From the repository root:

    go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
    Push-Location frontend
    bun install
    Pop-Location
    task dev

The Wails development configuration runs scripts/prepare-native-runtime.ps1 before starting the Go process. This makes direct wails3 dev launches work as well as task dev. The script downloads the official Interception 1.0.1 x64 DLL and builds the pinned whisper.cpp Vulkan runtime. Both outputs are stored in the ignored backend/cache/native/windows/amd64 directory and embedded into the Go executable at compile time.

The first Whisper runtime build uses CMake FetchContent to retrieve the pinned whisper.cpp and SPIRV-Headers sources. CMake intermediate files stay under the ignored build/native-whisper directory. The cache is validated using SHA-256 and source fingerprints; it is regenerated when its inputs change.

The task dev command generates a development resource file using build/windows/wails-dev.manifest (asInvoker) before starting Wails. This prevents Windows error 740 when Wails invokes go run ./backend. It does not change the release manifest. To test Interception from development mode, start the terminal elevated.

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

Go tests:

    # Prepare the embedded Windows-only assets first when testing on Windows.
    powershell -NoProfile -ExecutionPolicy Bypass -File scripts/prepare-native-runtime.ps1
    go test ./...

## Interception keyboard output

The Interception 1.0.1 x64 user-mode DLL is fetched from the official upstream release during development/release preparation, SHA-256 verified, and embedded into the application. When Interception is enabled, the application extracts its embedded copy to the per-user runtime directory because the native API loads the DLL from a filesystem path.

The Interception kernel driver is separate and must be installed in Windows. The application can download and launch the upstream driver installer when requested; embedding the user-mode DLL does not install or replace the kernel driver. The required LGPL-3.0 license notice remains in backend/resources/licenses/Interception-LGPL-3.0.txt.

## Speech engines and models

Speech recognition and synthesis assets are provisioned automatically. Models and Sherpa-ONNX runtime files are downloaded into the user's application data directory on first use; they are not stored in the repository.

- **Recognition:** whisper.cpp v1.9.5 with the Hungarian fine-tuned Whisper Large-v3 Turbo Q5_0 GGML model. The model is downloaded and SHA-256 verified on first use.
- **GPU acceleration:** the native Whisper runtime is built with the GGML Vulkan backend. Vulkan can use supported NVIDIA, AMD, and Intel GPUs without a CUDA or cuDNN installation. If Vulkan is unavailable or GPU initialization fails, recognition falls back to CPU. Runtime-dispatched CPU backends are included in the embedded runtime.
- **Recognition mode:** audio is captured as mono 16 kHz float32 and decoded locally after push-to-talk recording ends. The model stays loaded between recordings. Transcription is not streamed while the user is speaking.
- **Recognition language:** Hungarian, matching the fine-tuned model.
- **Speech synthesis:** Sherpa-ONNX v1.13.8 with Piper voices. Hungarian uses Berta medium; English uses LibriTTS-R medium.

The Whisper DLL runtime is built during development/release preparation and embedded from the ignored cache. At first launch the app extracts it to the user's application data directory. The model and Sherpa-ONNX TTS assets are downloaded separately at runtime. Once those assets are cached, recognition and synthesis run locally without network access.

## Unicode keyboard output

The standard Windows backend uses UTF-16 KEYEVENTF_UNICODE input. Interception mode sends mapped physical scan codes through the Interception driver and remains strictly HID-based: if a character cannot be represented by the supported Hungarian keyboard mapping, the operation returns an explicit error. Interception mode does not silently fall back to Win32 Unicode SendInput.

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

Streaming/partial recognition, updater integration, release packaging, and end-to-end testing against real microphones and target applications remain to be completed.
