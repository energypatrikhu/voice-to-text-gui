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
	sherpaASRSampleRate = 16000
	sherpaASRInputChunk = 3200 // 200 ms at 16 kHz
	sherpaASRTailPadding = 4800 // 300 ms at 16 kHz
)

// sherpaASREngine owns one resident Sherpa-ONNX Nemotron recognizer. Each
// recording gets its own stream, and the stream is explicitly conditioned to
// Hungarian before any audio is submitted.
type sherpaASREngine struct {
	library    windows.Handle
	recognizer uintptr
	mu         sync.Mutex

	destroyRecognizer func(uintptr)
	createStream      func(uintptr) uintptr
	destroyStream     func(uintptr)
	acceptWaveform    func(uintptr, int32, *float32, int32)
	isReady           func(uintptr, uintptr) int32
	decode            func(uintptr, uintptr)
	getResult         func(uintptr, uintptr) uintptr
	destroyResult     func(uintptr)
	inputFinished     func(uintptr)
	setOption         func(uintptr, *byte, *byte)
	resetStream       func(uintptr, uintptr)
	isEndpoint        func(uintptr, uintptr) int32
}

func newSherpaASREngine(libraryPath, encoderPath, decoderPath, joinerPath, tokensPath string) (_ *sherpaASREngine, err error) {
	const (
		loadLibrarySearchDLLLoadDir  = 0x00000100
		loadLibrarySearchDefaultDirs = 0x00001000
	)
	library, err := windows.LoadLibraryEx(libraryPath, 0, loadLibrarySearchDLLLoadDir|loadLibrarySearchDefaultDirs)
	if err != nil {
		return nil, fmt.Errorf("load Sherpa-ONNX C API (%s): %w", libraryPath, err)
	}

	engine := &sherpaASREngine{library: library}
	ok := false
	defer func() {
		if !ok {
			_ = windows.FreeLibrary(library)
		}
	}()

	bind := func(target any, name string) (bindErr error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				bindErr = fmt.Errorf("bind Sherpa-ONNX function %s: %v", name, recovered)
			}
		}()
		purego.RegisterLibFunc(target, uintptr(library), name)
		return nil
	}

	var createRecognizer func(*byte) uintptr
	for _, item := range []struct {
		target any
		name   string
	}{
		{&createRecognizer, "SherpaOnnxCreateOnlineRecognizer"},
		{&engine.destroyRecognizer, "SherpaOnnxDestroyOnlineRecognizer"},
		{&engine.createStream, "SherpaOnnxCreateOnlineStream"},
		{&engine.destroyStream, "SherpaOnnxDestroyOnlineStream"},
		{&engine.acceptWaveform, "SherpaOnnxOnlineStreamAcceptWaveform"},
		{&engine.isReady, "SherpaOnnxIsOnlineStreamReady"},
		{&engine.decode, "SherpaOnnxDecodeOnlineStream"},
		{&engine.getResult, "SherpaOnnxGetOnlineStreamResult"},
		{&engine.destroyResult, "SherpaOnnxDestroyOnlineRecognizerResult"},
		{&engine.inputFinished, "SherpaOnnxOnlineStreamInputFinished"},
		{&engine.setOption, "SherpaOnnxOnlineStreamSetOption"},
		{&engine.resetStream, "SherpaOnnxOnlineStreamReset"},
		{&engine.isEndpoint, "SherpaOnnxOnlineStreamIsEndpoint"},
	} {
		if err := bind(item.target, item.name); err != nil {
			return nil, err
		}
	}

	// Sherpa-ONNX v1.13.8 C ABI on Windows x64. These offsets are for
	// SherpaOnnxOnlineRecognizerConfig, from c-api.h. The struct is
	// zero-initialized; only the transducer, CPU provider, explicit Nemotron
	// model type, BPE unit, greedy decoder and endpoint rules are populated.
	storage := new([40]uintptr) // 320 bytes; C struct is smaller.
	base := unsafe.Pointer(&storage[0])
	writeI32 := func(offset uintptr, value int32) {
		*(*int32)(unsafe.Add(base, offset)) = value
	}
	writeF32 := func(offset uintptr, value float32) {
		*(*float32)(unsafe.Add(base, offset)) = value
	}
	writePtr := func(offset uintptr, value *byte) {
		*(*uintptr)(unsafe.Add(base, offset)) = uintptr(unsafe.Pointer(value))
	}

	encoderBytes := append([]byte(encoderPath), 0)
	decoderBytes := append([]byte(decoderPath), 0)
	joinerBytes := append([]byte(joinerPath), 0)
	tokensBytes := append([]byte(tokensPath), 0)
	cpuBytes := []byte("cpu\x00")
	bpeBytes := []byte("bpe\x00")
	greedyBytes := []byte("greedy_search\x00")
	threads := max(1, min(4, runtime.NumCPU()/2))

	nemotronTypeBytes := []byte("nemotron\x00")

	writeI32(0, sherpaASRSampleRate)       // feat_config.sample_rate
	writeI32(4, 128)                      // feat_config.feature_dim (Nemotron requires 128)
	writePtr(8, &encoderBytes[0])         // model_config.transducer.encoder
	writePtr(16, &decoderBytes[0])        // model_config.transducer.decoder
	writePtr(24, &joinerBytes[0])         // model_config.transducer.joiner
	writePtr(56, &tokensBytes[0])         // model_config.tokens
	writeI32(64, int32(threads))          // model_config.num_threads
	writePtr(72, &cpuBytes[0])            // model_config.provider
	writePtr(88, &nemotronTypeBytes[0])  // model_config.model_type
	writePtr(96, &bpeBytes[0])            // model_config.modeling_unit
	writePtr(144, &greedyBytes[0])        // decoding_method
	writeI32(156, 1)                 // enable_endpoint
	writeF32(160, 2.4)               // rule1_min_trailing_silence
	writeF32(164, 1.2)               // rule2_min_trailing_silence
	writeF32(168, 20.0)              // rule3_min_utterance_length

	engine.recognizer = createRecognizer((*byte)(base))
	runtime.KeepAlive(storage)
	runtime.KeepAlive(encoderBytes)
	runtime.KeepAlive(decoderBytes)
	runtime.KeepAlive(joinerBytes)
	runtime.KeepAlive(tokensBytes)
	runtime.KeepAlive(cpuBytes)
	runtime.KeepAlive(bpeBytes)
	runtime.KeepAlive(greedyBytes)
	runtime.KeepAlive(nemotronTypeBytes)
	if engine.recognizer == 0 {
		return nil, fmt.Errorf("Sherpa-ONNX could not initialize the Nemotron 3.5 recognizer; verify the runtime and model files")
	}

	ok = true
	return engine, nil
}

func (e *sherpaASREngine) Transcribe(samples []float32) (string, error) {
	if e == nil {
		return "", fmt.Errorf("speech recognition model is not loaded")
	}
	if len(samples) == 0 {
		return "", nil
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.recognizer == 0 {
		return "", fmt.Errorf("speech recognition model is not loaded")
	}

	stream := e.createStream(e.recognizer)
	if stream == 0 {
		return "", fmt.Errorf("Sherpa-ONNX could not create an ASR stream")
	}
	defer e.destroyStream(stream)

	languageKey := []byte("language\x00")
	languageValue := []byte(sherpaASRLanguage + "\x00")
	e.setOption(stream, &languageKey[0], &languageValue[0])
	runtime.KeepAlive(languageKey)
	runtime.KeepAlive(languageValue)

	var segments []string
	appendCurrentResult := func() error {
		result := e.getResult(e.recognizer, stream)
		if result == 0 {
			return fmt.Errorf("Sherpa-ONNX returned no streaming recognition result")
		}
		defer e.destroyResult(result)

		textPointer := *(*uintptr)(unsafe.Pointer(result))
		if textPointer == 0 {
			return nil
		}
		length := cStringLength(textPointer)
		if length > 0 {
			if part := strings.TrimSpace(unsafe.String((*byte)(unsafe.Pointer(textPointer)), length)); part != "" {
				segments = append(segments, part)
			}
		}
		return nil
	}
	decodeReady := func() {
		for e.isReady(e.recognizer, stream) != 0 {
			e.decode(e.recognizer, stream)
		}
	}

	for start := 0; start < len(samples); start += sherpaASRInputChunk {
		end := min(start+sherpaASRInputChunk, len(samples))
		chunk := samples[start:end]
		e.acceptWaveform(stream, sherpaASRSampleRate, &chunk[0], int32(len(chunk)))
		runtime.KeepAlive(chunk)
		decodeReady()

		if e.isEndpoint(e.recognizer, stream) != 0 {
			if err := appendCurrentResult(); err != nil {
				return "", err
			}
			e.resetStream(e.recognizer, stream)
			// Reset starts a new utterance; explicitly reapply the fixed
			// language so no utterance can fall back to auto-detection.
			e.setOption(stream, &languageKey[0], &languageValue[0])
		}
	}

	tail := make([]float32, sherpaASRTailPadding)
	e.acceptWaveform(stream, sherpaASRSampleRate, &tail[0], int32(len(tail)))
	runtime.KeepAlive(tail)
	e.inputFinished(stream)
	decodeReady()

	if err := appendCurrentResult(); err != nil {
		return "", err
	}
	return mergeSherpaChunks(segments), nil
}

// mergeSherpaChunks removes repeated words at adjacent decoded segment
// boundaries. Streaming endpoint results can contain a short repeated tail.
func mergeSherpaChunks(chunks []string) string {
	var words []string
	for _, chunk := range chunks {
		next := strings.Fields(chunk)
		if len(next) == 0 {
			continue
		}
		overlap := 0
		limit := min(12, min(len(words), len(next)))
		for n := limit; n > 0; n-- {
			match := true
			for i := 0; i < n; i++ {
				trimChars := ".,!?;:" + "'" + "()[]{}"
				left := strings.Trim(strings.ToLower(words[len(words)-n+i]), trimChars)
				right := strings.Trim(strings.ToLower(next[i]), trimChars)
				if left != right {
					match = false
					break
				}
			}
			if match {
				overlap = n
				break
			}
		}
		words = append(words, next[overlap:]...)
	}
	return strings.Join(words, " ")
}

func cStringLength(pointer uintptr) int {
	if pointer == 0 {
		return 0
	}
	for i := 0; i < 16*1024*1024; i++ {
		if *(*byte)(unsafe.Add(unsafe.Pointer(pointer), uintptr(i))) == 0 {
			return i
		}
	}
	return 0
}

func (e *sherpaASREngine) Close() {
	if e == nil {
		return
	}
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
