//go:build windows

package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

const (
	loadLibrarySearchDLLLoadDir = 0x00000100
	loadLibrarySearchDefaultDirs = 0x00001000
)

type whisperASREngine struct {
	library windows.Handle
	handle uintptr
	dllDirectoryCookie uintptr
	provider string
	threads int32
	mu sync.Mutex
	warmed bool

	create func(*byte, *byte, int32, *byte, int32, *byte, int32) uintptr
	transcribe func(uintptr, *float32, int32, *byte, *byte, int32, *byte, int32) int32
	warmup func(uintptr, *byte, int32) int32
	destroy func(uintptr)
}

func whisperASRLanguageCode(string) string {
	// This fine-tune is trained for Hungarian; always use its native language.
	return "hu"
}

func whisperCString(value string) []byte {
	return append([]byte(value), 0)
}

func whisperBufferString(value []byte) string {
	for i, b := range value {
		if b == 0 {
			return string(value[:i])
		}
	}
	return string(value)
}

func newWhisperASREngine(libraryPath, modelPath, runtimeDir string) (_ *whisperASREngine, err error) {
	engine := &whisperASREngine{threads: int32(max(1, min(8, runtime.NumCPU())))}
	runtimePathUTF16, err := windows.UTF16PtrFromString(runtimeDir)
	if err != nil {
		return nil, fmt.Errorf("encode Whisper runtime directory: %w", err)
	}
	cookie, err := windows.AddDllDirectory(runtimePathUTF16)
	if err != nil {
		return nil, fmt.Errorf("register Whisper runtime DLL directory: %w", err)
	}
	engine.dllDirectoryCookie = cookie
	library, err := windows.LoadLibraryEx(libraryPath, 0, loadLibrarySearchDLLLoadDir|loadLibrarySearchDefaultDirs)
	if err != nil {
		_ = windows.RemoveDllDirectory(cookie)
		return nil, fmt.Errorf("load native Whisper wrapper (%s): %w", libraryPath, err)
	}
	engine.library = library
	ok := false
	defer func() {
		if !ok {
			_ = windows.FreeLibrary(library)
			if engine.dllDirectoryCookie != 0 {
				_ = windows.RemoveDllDirectory(engine.dllDirectoryCookie)
				engine.dllDirectoryCookie = 0
			}
		}
	}()
	bind := func(target any, name string) (bindErr error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				bindErr = fmt.Errorf("bind native Whisper function %s: %v", name, recovered)
			}
		}()
		purego.RegisterLibFunc(target, uintptr(library), name)
		return nil
	}
	for _, item := range []struct {
		target any
		name string
	}{
		{&engine.create, "voice_whisper_create"},
		{&engine.transcribe, "voice_whisper_transcribe"},
		{&engine.warmup, "voice_whisper_warmup"},
		{&engine.destroy, "voice_whisper_free"},
	} {
		if err := bind(item.target, item.name); err != nil {
			return nil, err
		}
	}
	model := whisperCString(modelPath)
	runtimePath := whisperCString(runtimeDir)
	provider := make([]byte, 512)
	errorBuffer := make([]byte, 2048)
	engine.handle = engine.create(
		&model[0], &runtimePath[0], engine.threads,
		&provider[0], int32(len(provider)),
		&errorBuffer[0], int32(len(errorBuffer)),
	)
	runtime.KeepAlive(model)
	runtime.KeepAlive(runtimePath)
	runtime.KeepAlive(provider)
	runtime.KeepAlive(errorBuffer)
	if engine.handle == 0 {
		return nil, fmt.Errorf("initialize whisper.cpp: %s", whisperBufferString(errorBuffer))
	}
	engine.provider = whisperBufferString(provider)
	if engine.provider == "" {
		engine.provider = "CPU"
	}
	ok = true
	return engine, nil
}

// WarmUp runs a discarded inference to initialize the selected CPU/Vulkan
// execution path before the first user recording. It never returns or inserts
// the synthetic warm-up transcript into the active application.
func (e *whisperASREngine) WarmUp() error {
	if e == nil {
		return fmt.Errorf("Whisper recognizer is not loaded")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.handle == 0 {
		return fmt.Errorf("Whisper recognizer is not loaded")
	}
	if e.warmed {
		return nil
	}
	if e.warmup == nil {
		return fmt.Errorf("native Whisper warm-up function is unavailable")
	}
	errorBuffer := make([]byte, 2048)
	status := e.warmup(e.handle, &errorBuffer[0], int32(len(errorBuffer)))
	runtime.KeepAlive(errorBuffer)
	if status != 0 {
		return fmt.Errorf("native Whisper warm-up: %s (status %d)", whisperBufferString(errorBuffer), status)
	}
	e.warmed = true
	return nil
}

func (e *whisperASREngine) Transcribe(samples []float32, language string) (string, error) {
	if e == nil {
		return "", fmt.Errorf("Whisper recognizer is not loaded")
	}
	if len(samples) == 0 {
		return "", nil
	}
	if len(samples) > int(^uint32(0)>>1) {
		return "", fmt.Errorf("audio recording is too large for whisper.cpp")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.handle == 0 {
		return "", fmt.Errorf("Whisper recognizer is not loaded")
	}
	languageBytes := whisperCString(whisperASRLanguageCode(language))
	transcript := make([]byte, 256*1024)
	errorBuffer := make([]byte, 2048)
	status := e.transcribe(
		e.handle, &samples[0], int32(len(samples)), &languageBytes[0],
		&transcript[0], int32(len(transcript)), &errorBuffer[0], int32(len(errorBuffer)),
	)
	runtime.KeepAlive(samples)
	runtime.KeepAlive(languageBytes)
	runtime.KeepAlive(transcript)
	runtime.KeepAlive(errorBuffer)
	if status != 0 {
		return "", fmt.Errorf("native Whisper transcription: %s (status %d)", whisperBufferString(errorBuffer), status)
	}
	return strings.TrimSpace(whisperBufferString(transcript)), nil
}

func (e *whisperASREngine) Close() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.handle != 0 && e.destroy != nil {
		e.destroy(e.handle)
		e.handle = 0
	}
	if e.library != 0 {
		_ = windows.FreeLibrary(e.library)
		e.library = 0
	}
	if e.dllDirectoryCookie != 0 {
		_ = windows.RemoveDllDirectory(e.dllDirectoryCookie)
		e.dllDirectoryCookie = 0
	}
}
