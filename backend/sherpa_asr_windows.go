//go:build windows

package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

const (
	sherpaASRChunkSeconds = 30
	sherpaASROverlapSeconds = 1
)

// sherpaASREngine owns one resident Sherpa-ONNX offline recognizer. Each
// recording gets a short-lived stream; the expensive ONNX model stays loaded.
type sherpaASREngine struct {
	library windows.Handle
	recognizer uintptr
	mu sync.Mutex

	destroyRecognizer func(uintptr)
	createStream func(uintptr) uintptr
	destroyStream func(uintptr)
	acceptWaveform func(uintptr, int32, *float32, int32)
	decode func(uintptr, uintptr)
	getResult func(uintptr) uintptr
	destroyResult func(uintptr)
}

func newSherpaASREngine(libraryPath, modelPath, tokensPath string) (_ *sherpaASREngine, err error) {
	const (
		loadLibrarySearchDLLLoadDir = 0x00000100
		loadLibrarySearchDefaultDirs = 0x00001000
	)
	library, err := windows.LoadLibraryEx(libraryPath, 0, loadLibrarySearchDLLLoadDir|loadLibrarySearchDefaultDirs)
	if err != nil {
		return nil, fmt.Errorf("load Sherpa-ONNX C API (%s): %w", libraryPath, err)
	}
	engine := &sherpaASREngine{library: library}
	ok := false
	defer func() {
		if !ok { _ = windows.FreeLibrary(library) }
	}()
	bind := func(target any, name string) (bindErr error) {
		defer func() {
			if recovered := recover(); recovered != nil { bindErr = fmt.Errorf("bind Sherpa-ONNX function %s: %v", name, recovered) }
		}()
		purego.RegisterLibFunc(target, uintptr(library), name)
		return nil
	}
	var createRecognizer func(*byte) uintptr
	for _, item := range []struct{ target any; name string }{
		{&createRecognizer, "SherpaOnnxCreateOfflineRecognizer"},
		{&engine.destroyRecognizer, "SherpaOnnxDestroyOfflineRecognizer"},
		{&engine.createStream, "SherpaOnnxCreateOfflineStream"},
		{&engine.destroyStream, "SherpaOnnxDestroyOfflineStream"},
		{&engine.acceptWaveform, "SherpaOnnxAcceptWaveformOffline"},
		{&engine.decode, "SherpaOnnxDecodeOfflineStream"},
		{&engine.getResult, "SherpaOnnxGetOfflineStreamResult"},
		{&engine.destroyResult, "SherpaOnnxDestroyOfflineRecognizerResult"},
	} {
		if err := bind(item.target, item.name); err != nil { return nil, err }
	}

	// Sherpa-ONNX v1.13.8 C ABI (Windows x64). The config is zero-initialized;
	// only the feature config, shared model fields, Omnilingual sub-config,
	// and decoding method are populated. Offsets follow c-api.h.
	storage := new([80]uintptr) // 640 bytes; C struct occupies 608 bytes.
	base := unsafe.Pointer(&storage[0])
	writeI32 := func(offset uintptr, value int32) {
		*(*int32)(unsafe.Add(base, offset)) = value
	}
	writePtr := func(offset uintptr, value *byte) {
		*(*uintptr)(unsafe.Add(base, offset)) = uintptr(unsafe.Pointer(value))
	}
	modelBytes := append([]byte(modelPath), 0)
	tokensBytes := append([]byte(tokensPath), 0)
	cpuBytes := []byte("cpu\x00")
	greedyBytes := []byte("greedy_search\x00")
	threads := max(1, min(4, runtime.NumCPU()/2))
	writeI32(0, 16000)             // feat_config.sample_rate
	writeI32(4, 80)                 // feat_config.feature_dim
	writePtr(8+96, &tokensBytes[0]) // model_config.tokens
	writeI32(8+104, int32(threads))
	writePtr(8+112, &cpuBytes[0])   // model_config.provider
	writePtr(8+296, &modelBytes[0]) // model_config.omnilingual.model
	writePtr(528, &greedyBytes[0])  // decoding_method

	engine.recognizer = createRecognizer((*byte)(base))
	runtime.KeepAlive(storage)
	runtime.KeepAlive(modelBytes)
	runtime.KeepAlive(tokensBytes)
	runtime.KeepAlive(cpuBytes)
	runtime.KeepAlive(greedyBytes)
	if engine.recognizer == 0 {
		return nil, fmt.Errorf("Sherpa-ONNX could not initialize the Omnilingual CTC recognizer; check the runtime/model compatibility and model files")
	}
	ok = true
	return engine, nil
}

func (e *sherpaASREngine) Transcribe(samples []float32) (string, error) {
	if e == nil { return "", fmt.Errorf("speech recognition model is not loaded") }
	if len(samples) == 0 { return "", nil }
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.recognizer == 0 { return "", fmt.Errorf("speech recognition model is not loaded") }

	const sampleRate = 16000
	chunkSize := sherpaASRChunkSeconds * sampleRate
	overlap := sherpaASROverlapSeconds * sampleRate
	var chunks []string
	for start := 0; start < len(samples); {
		end := min(start+chunkSize, len(samples))
		chunk := samples[start:end]
		stream := e.createStream(e.recognizer)
		if stream == 0 { return "", fmt.Errorf("Sherpa-ONNX could not create an offline ASR stream") }
		e.acceptWaveform(stream, sampleRate, &chunk[0], int32(len(chunk)))
		runtime.KeepAlive(chunk)
		e.decode(e.recognizer, stream)
		result := e.getResult(stream)
		if result == 0 {
			e.destroyStream(stream)
			return "", fmt.Errorf("Sherpa-ONNX returned no recognition result")
		}
		textPtr := *(*uintptr)(unsafe.Pointer(result))
		part := ""
		if textPtr != 0 { part = strings.TrimSpace(unsafe.String((*byte)(unsafe.Pointer(textPtr)), cStringLength(textPtr))) }
		e.destroyResult(result)
		e.destroyStream(stream)
		if part != "" { chunks = append(chunks, part) }
		if end == len(samples) { break }
		start = end - overlap
	}
	return mergeSherpaChunks(chunks), nil
}

func cStringLength(pointer uintptr) int {
	if pointer == 0 { return 0 }
	for i := 0; i < 16*1024*1024; i++ {
		if *(*byte)(unsafe.Add(unsafe.Pointer(pointer), uintptr(i))) == 0 { return i }
	}
	return 0
}

func mergeSherpaChunks(chunks []string) string {
	var words []string
	for _, chunk := range chunks {
		next := strings.Fields(chunk)
		if len(next) == 0 { continue }
		overlap := 0
		limit := min(12, min(len(words), len(next)))
		for n := limit; n > 0; n-- {
			match := true
			for i := 0; i < n; i++ {
				left := strings.Trim(strings.ToLower(words[len(words)-n+i]), ".,!?;:\"'()[]{}")
				right := strings.Trim(strings.ToLower(next[i]), ".,!?;:\"'()[]{}")
				if left != right { match = false; break }
			}
			if match { overlap = n; break }
		}
		words = append(words, next[overlap:]...)
	}
	return strings.Join(words, " ")
}

func (e *sherpaASREngine) Close() {
	if e == nil { return }
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.recognizer != 0 && e.destroyRecognizer != nil {
		e.destroyRecognizer(e.recognizer)
		e.recognizer = 0
	}
	if e.library != 0 {
		_ = windows.FreeLibrary(e.library)
		e.library = 0
	}
}
