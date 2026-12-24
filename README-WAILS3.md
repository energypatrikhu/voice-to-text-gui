# Voice To Text — Wails 3 port

This branch is the native Windows migration of the original Electron application. It retains the Svelte 5 interface and replaces Electron with Wails 3 and a Go backend.

## Requirements

- Windows 10/11 x64
- Administrator approval at startup (the Windows manifest preserves the original `requireAdministrator` execution level)
- Go 1.26+
- Wails 3.1.0 CLI
- Bun
- Microsoft WebView2 Runtime
- Microsoft Visual C++ Redistributable (for the Sherpa-ONNX shared runtime)

## Development

    go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
    bun install
    wails3 dev -config ./build/config.yml -port 9245

Build a Windows x64 executable:

    go mod tidy
    bun install
    bun run build:frontend
    wails3 build -config ./build/config.yml -platform windows/amd64

## Local speech engine files

The application does not silently download hundreds of megabytes on first launch. Put the binaries and models in:

    %APPDATA%\voice-to-text\speech\

### Speech recognition — whisper.cpp

Expected files:

    speech\
      whisper-cli.exe
      models\
        ggml-pusmogo-hu-q5_0.bin
        ggml-large-v3-turbo-q5_0.bin

For Hungarian, the default model is [Pusmogo HU 001](https://huggingface.co/vatsonai/pusmogo-hu-001), a Hungarian fine-tune packaged for whisper.cpp. It is approximately 574 MB and its model card specifies the language as hu.

For English, supply the whisper.cpp ggml-large-v3-turbo-q5_0.bin model.

The whisper.cpp executable can be obtained from the [whisper.cpp project](https://github.com/ggml-org/whisper.cpp). Override the paths with:

- VOICE_TO_TEXT_WHISPER_BIN
- VOICE_TO_TEXT_WHISPER_MODEL_HU
- VOICE_TO_TEXT_WHISPER_MODEL_EN

The configured custom words and phrases are passed to whisper.cpp as an initial prompt. This is a recognition hint, not a hard vocabulary constraint.

### Speech synthesis — Sherpa-ONNX

The default executable path is:

    speech\sherpa-onnx-offline-tts.exe

Use the Windows x64 shared TTS runtime from [Sherpa-ONNX releases](https://github.com/k2-fsa/sherpa-onnx/releases). The shared archive contains bin\sherpa-onnx-offline-tts.exe and runtime DLLs in lib\; place the DLLs beside the executable or on the process DLL search path.

Expected voice layout:

    speech\
      voices\
        hu_HU-berta-medium\
          hu_HU-berta-medium.onnx
          hu_HU-berta-medium.tokens.txt
        en_US-libritts_r-medium\
          en_US-libritts_r-medium.onnx
          en_US-libritts_r-medium.tokens.txt

The Hungarian Berta and English LibriTTS-R Piper-format models are available in the [Piper voices prepared for Sherpa-ONNX](https://huggingface.co/XODalG/piper-voices-sherpa). Preserve and review the licence information for the exact voice files you download.

Override the executable, model, or token file paths with:

- VOICE_TO_TEXT_TTS_BIN
- VOICE_TO_TEXT_TTS_MODEL_HU
- VOICE_TO_TEXT_TTS_MODEL_EN
- VOICE_TO_TEXT_TTS_TOKENS_HU
- VOICE_TO_TEXT_TTS_TOKENS_EN

The CLI output path and positional text arguments follow Sherpa-ONNX's offline TTS example. Generated audio is played through WASAPI; no audio file is left behind after playback.

## Current migration scope

Implemented in this branch:

- Wails 3 host and Svelte frontend.
- Electron IPC compatibility bridge over Wails service calls and events.
- Settings and macros persistence.
- Windows global keyboard and mouse hooks.
- Hold-to-talk and toggle activation, configurable shortcuts, allow-list checks, Escape-to-cancel-recording, and auto-release.
- WASAPI microphone capture and WASAPI playback.
- Local whisper.cpp transcription with Hungarian and English model selection.
- Sherpa-ONNX offline speech synthesis.
- Unicode text injection through Windows SendInput, independent of the active keyboard layout.
- Original command aliases for active window, exit, MTA mode, active keys, MTA exit, update placeholder, and macros.

Still to migrate or validate:

- Streaming/partial recognition while the shortcut is held.
- Automatic update flow and release packaging.
- Interception driver integration.
- End-to-end testing against actual microphones, target applications, and installed voice models.

The Windows CI workflow builds and tests this branch. A successful CI build does not replace testing text injection and audio on the target machine.
