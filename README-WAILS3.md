# Wails 3 migration (in progress)

This branch replaces Electron with Wails 3 while retaining the Svelte 5 interface. The old `window.electron` IPC calls are temporarily routed through a Wails service compatibility bridge.

## Requirements

- Windows 10/11 x64
- Go 1.26+
- Wails 3.1.0 CLI
- Bun
- WebView2 Runtime

## Run

```powershell
bun install
wails3 dev -config ./build/config.yml -port 9245
```

## Local speech engines

The Windows backend records microphone audio with WASAPI and invokes `whisper.cpp` when the activation shortcut is released. It uses Hungarian by default.

Put the following files under `%APPDATA%\voice-to-text\speech`:

- `whisper-cli.exe`
- `models\ggml-pusmogo-hu-q5_0.bin` (Hungarian)
- optional `models\ggml-large-v3-turbo-q5_0.bin` (English)

Override paths with `VOICE_TO_TEXT_WHISPER_BIN`, `VOICE_TO_TEXT_WHISPER_MODEL_HU`, and `VOICE_TO_TEXT_WHISPER_MODEL_EN`.

Hungarian synthesis uses Sherpa-ONNX with the `hu_HU-berta-medium` voice. English synthesis uses `en_US-libritts_r-medium`. Place the Sherpa ONNX TTS executable and model/token/espeak data files under `speech\voices\<voice>`, or set the corresponding `VOICE_TO_TEXT_TTS_*` environment variables.

Sherpa-ONNX runtime and each voice model have separate licenses. Review model licenses before redistribution.

## Port status

This is an initial migration scaffold, not a feature-complete replacement yet. It establishes the Wails host, Go service IPC, config/macros persistence, Windows low-level keyboard input, WASAPI capture, Whisper CLI integration, Sherpa-ONNX TTS invocation, and SendInput-based text injection. The original command set, updater, Interception driver integration, partial/streaming transcription, custom sound packaging, and full test coverage still need migration and validation.
