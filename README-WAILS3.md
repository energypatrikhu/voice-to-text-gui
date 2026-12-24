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
    wails3 generate icons -input build/appicon.png -macfilename build/darwin/icon.icns -windowsfilename build/windows/icon.ico
    wails3 generate syso -arch amd64 -icon build/windows/icon.ico -manifest build/windows/wails.exe.manifest -out wails_windows_amd64.syso
    New-Item -ItemType Directory -Force bin | Out-Null
    go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui" -o bin/voice-to-text.exe .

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

### Speech synthesis — Sherpa-ONNX v1.13.8

This branch currently targets **Sherpa-ONNX v1.13.8** because its offline Piper TTS CLI still supports the bundled `espeak-ng-data` phonemizer directory. Do not mix it with a v2.x executable: v2 removed that option and requires an external phonemizer or lexicon.

Download the Windows x64 shared runtime from the [v1.13.8 release](https://github.com/k2-fsa/sherpa-onnx/releases/tag/v1.13.8). Use the `win-x64-shared-MT-Release` archive. Put `sherpa-onnx-offline-tts.exe` and the DLLs from the archive's `bin`/`lib` folders together under:

`%APPDATA%\voice-to-text\speech\`

Download the voice archives from the Sherpa-ONNX [TTS models release](https://github.com/k2-fsa/sherpa-onnx/releases/tag/tts-models):

- [Hungarian Berta medium](https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/vits-piper-hu_HU-berta-medium.tar.bz2)
- [English LibriTTS-R medium](https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/vits-piper-en_US-libritts_r-medium.tar.bz2)

Extract and place the model directory contents as follows:

```text
speech\
  sherpa-onnx-offline-tts.exe
  voices\
    hu_HU-berta-medium\
      hu_HU-berta-medium.onnx
      tokens.txt
      espeak-ng-data\
        phontab
        phonindex
        phondata
        intonations
    en_US-libritts_r-medium\
      en_US-libritts_r-medium.onnx
      tokens.txt
      espeak-ng-data\
        phontab
        phonindex
        phondata
        intonations
```

The archive's remaining espeak-ng data files should also be kept in place. The application checks for the four required data files before starting synthesis.

Override the executable, model, token, or espeak data paths with:

- `VOICE_TO_TEXT_TTS_BIN`
- `VOICE_TO_TEXT_TTS_MODEL_HU`
- `VOICE_TO_TEXT_TTS_MODEL_EN`
- `VOICE_TO_TEXT_TTS_TOKENS_HU`
- `VOICE_TO_TEXT_TTS_TOKENS_EN`
- `VOICE_TO_TEXT_TTS_DATA_HU`
- `VOICE_TO_TEXT_TTS_DATA_EN`

Generated WAV audio is played through WASAPI and deleted after playback.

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
