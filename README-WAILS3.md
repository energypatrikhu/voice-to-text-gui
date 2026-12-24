# Voice To Text — Wails 3

A native Windows desktop application built with Wails 3, Go, and Svelte 5.

## Requirements

- Windows 10/11 x64
- Administrator approval at startup
- Go 1.26+
- Wails 3.1.0 CLI
- Bun
- Microsoft WebView2 Runtime
- Microsoft Visual C++ Redistributable for the Sherpa-ONNX shared runtime

## Development

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
bun install
wails3 dev -config ./build/config.yml -port 9245
```

## Build

```powershell
bun install
bun run build:frontend
wails3 generate icons -input build/appicon.png -windowsfilename build/windows/icon.ico
wails3 generate syso -arch amd64 -icon build/windows/icon.ico -manifest build/windows/wails.exe.manifest -out wails_windows_amd64.syso
New-Item -ItemType Directory -Force bin | Out-Null
go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui" -o bin/voice-to-text.exe .
```

Or run `task build` on Windows.

## Interception keyboard output

The optional Interception backend requires the Interception driver to be installed in Windows and its matching `interception.dll` beside the application executable. Download the pinned x64 runtime after building the frontend and before building the executable:

```powershell
bun run build:frontend
./scripts/download-interception-runtime.ps1 -Destination bin
go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui" -o bin/voice-to-text.exe .
```

The settings page enables the Interception option only when `keyboard.sys` and `mouse.sys` are present in `%SystemRoot%\\System32\\drivers`. The application initializes the DLL only when the setting is enabled; otherwise it uses `SendInput`. `VOICE_TO_TEXT_INTERCEPTION_DLL` can override the DLL path.

## Speech engine files

The application expects local speech engines under `%APPDATA%\voice-to-text\speech\`. Models are not downloaded automatically.

### Recognition — whisper.cpp

```text
speech\
  whisper-cli.exe
  models\
    ggml-pusmogo-hu-q5_0.bin
    ggml-large-v3-turbo-q5_0.bin
```

Hungarian defaults to [Pusmogo HU 001](https://huggingface.co/vatsonai/pusmogo-hu-001). English uses whisper.cpp's `ggml-large-v3-turbo-q5_0.bin`.

Override executable/model paths with `VOICE_TO_TEXT_WHISPER_BIN`, `VOICE_TO_TEXT_WHISPER_MODEL_HU`, and `VOICE_TO_TEXT_WHISPER_MODEL_EN`.

### Synthesis — Sherpa-ONNX v1.13.8

This branch uses **Sherpa-ONNX v1.13.8** because its offline Piper CLI supports the bundled `espeak-ng-data` directory. Do not mix it with a v2.x executable.

Download the [Windows x64 shared runtime](https://github.com/k2-fsa/sherpa-onnx/releases/tag/v1.13.8) and the [Hungarian Berta](https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/vits-piper-hu_HU-berta-medium.tar.bz2) and [English LibriTTS-R](https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/vits-piper-en_US-libritts_r-medium.tar.bz2) voice archives.

Expected layout:

```text
speech\
  sherpa-onnx-offline-tts.exe
  voices\
    hu_HU-berta-medium\
      hu_HU-berta-medium.onnx
      tokens.txt
      espeak-ng-data\
    en_US-libritts_r-medium\
      en_US-libritts_r-medium.onnx
      tokens.txt
      espeak-ng-data\
```

Keep all files from each archive's `espeak-ng-data` folder. Override the paths with `VOICE_TO_TEXT_TTS_BIN`, `VOICE_TO_TEXT_TTS_MODEL_HU`, `VOICE_TO_TEXT_TTS_MODEL_EN`, `VOICE_TO_TEXT_TTS_TOKENS_HU`, `VOICE_TO_TEXT_TTS_TOKENS_EN`, `VOICE_TO_TEXT_TTS_DATA_HU`, and `VOICE_TO_TEXT_TTS_DATA_EN`.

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

Streaming/partial recognition, updater integration, interception-driver integration, release packaging, and end-to-end testing against real microphones and target applications remain to be completed.
