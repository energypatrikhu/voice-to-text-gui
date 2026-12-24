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
	sherpaASRLanguage = "Hungarian"
)

// sherpaASREngine owns one resident Sherpa-ONNX Qwen3-ASR offline recognizer.
// Qwen3 is non-streaming: each push-to-talk recording is submitted as one
// complete waveform, decoded once, and then its stream is destroyed.
type sherpaASREngine struct {
	library    windows.Handle
	recognizer uintptr
	mu         sync.Mutex

	destroyRecognizer func(uintptr)
	createStream      func(uintptr) uintptr
	destroyStream     func(uintptr)
	acceptWaveform    func(uintptr, int32, *float32, int32)
	decode            func(uintptr, uintptr)
	getResult         func(uintptr) uintptr
	destroyResult     func(uintptr)
	setOption         func(uintptr, *byte, *byte)
	getOption         func(uintptr, *byte) uintptr
}

func newSherpaASREngine(libraryPath, convFrontendPath, encoderPath, decoderPath, tokenizerDir string) (_ *sherpaASREngine, err error) {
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
		{&createRecognizer, "SherpaOnnxCreateOfflineRecognizer"},
		{&engine.destroyRecognizer, "SherpaOnnxDestroyOfflineRecognizer"},
		{&engine.createStream, "SherpaOnnxCreateOfflineStream"},
		{&engine.destroyStream, "SherpaOnnxDestroyOfflineStream"},
		{&engine.acceptWaveform, "SherpaOnnxAcceptWaveformOffline"},
		{&engine.decode, "SherpaOnnxDecodeOfflineStream"},
		{&engine.getResult, "SherpaOnnxGetOfflineStreamResult"},
		{&engine.destroyResult, "SherpaOnnxDestroyOfflineRecognizerResult"},
		{&engine.setOption, "SherpaOnnxOfflineStreamSetOption"},
		{&engine.getOption, "SherpaOnnxOfflineStreamGetOption"},
	} {
		if err := bind(item.target, item.name); err != nil {
			return nil, err
		}
	}

	// Sherpa-ONNX v1.13.8 C ABI on Windows x64. These are offsets in
	// SherpaOnnxOfflineRecognizerConfig from the matching upstream c-api.h.
	// The struct is zero-initialized; Qwen3-ASR is the only selected model.
	// Qwen3 uses 128-dimensional features and detects the spoken language
	// automatically (Hungarian is included in its supported language list).
	storage := new([128]uintptr) // 1024 bytes; larger than the C config.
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

	convFrontendBytes := append([]byte(convFrontendPath), 0)
	encoderBytes := append([]byte(encoderPath), 0)
	decoderBytes := append([]byte(decoderPath), 0)
	tokenizerBytes := append([]byte(tokenizerDir), 0)
	cpuBytes := []byte("cpu\x00")
	greedyBytes := []byte("greedy_search\x00")
	emptyBytes := []byte{0}
	threads := max(1, min(4, runtime.NumCPU()/2))

	writeI32(0, sherpaASRSampleRate)      // feat_config.sample_rate
	writeI32(4, 128)                     // feat_config.feature_dim
	writeI32(112, int32(threads))        // model_config.num_threads
	writePtr(120, &cpuBytes[0])          // model_config.provider
	writePtr(416, &convFrontendBytes[0]) // model_config.qwen3_asr.conv_frontend
	writePtr(424, &encoderBytes[0])      // model_config.qwen3_asr.encoder
	writePtr(432, &decoderBytes[0])      // model_config.qwen3_asr.decoder
	writePtr(440, &tokenizerBytes[0])   // model_config.qwen3_asr.tokenizer
	writeI32(448, 512)                   // model_config.qwen3_asr.max_total_len
	writeI32(452, 128)                   // model_config.qwen3_asr.max_new_tokens
	writeF32(456, 1e-6)                  // model_config.qwen3_asr.temperature
	writeF32(460, 0.8)                   // model_config.qwen3_asr.top_p
	writeI32(464, 42)                    // model_config.qwen3_asr.seed
	writePtr(472, &emptyBytes[0])        // model_config.qwen3_asr.hotwords
	writePtr(528, &greedyBytes[0])      // decoding_method

	engine.recognizer = createRecognizer((*byte)(base))
	runtime.KeepAlive(storage)
	runtime.KeepAlive(convFrontendBytes)
	runtime.KeepAlive(encoderBytes)
	runtime.KeepAlive(decoderBytes)
	runtime.KeepAlive(tokenizerBytes)
	runtime.KeepAlive(cpuBytes)
	runtime.KeepAlive(greedyBytes)
	runtime.KeepAlive(emptyBytes)
	if engine.recognizer == 0 {
		return nil, fmt.Errorf("Sherpa-ONNX could not initialize the Qwen3-ASR recognizer; verify the runtime and model files")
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
		return "", fmt.Errorf("Sherpa-ONNX could not create an offline ASR stream")
	}
	defer e.destroyStream(stream)

	// Qwen3-ASR otherwise performs language detection on every short clip.
	// Force Hungarian so brief phrases are not misclassified as other languages.
	languageKey := []byte("language\x00")
	languageValue := []byte(sherpaASRLanguage + "\x00")
	e.setOption(stream, &languageKey[0], &languageValue[0])
	runtime.KeepAlive(languageKey)
	runtime.KeepAlive(languageValue)

	appliedLanguage := e.getOption(stream, &languageKey[0])
	if appliedLanguage == 0 {
		return "", fmt.Errorf("Sherpa-ONNX did not retain the forced %s language option", sherpaASRLanguage)
	}
	appliedLength := cStringLength(appliedLanguage)
	if appliedLength == 0 || !strings.EqualFold(
		unsafe.String((*byte)(unsafe.Pointer(appliedLanguage)), appliedLength),
		sherpaASRLanguage,
	) {
		return "", fmt.Errorf("Sherpa-ONNX language option mismatch; expected %q", sherpaASRLanguage)
	}
	runtime.KeepAlive(languageKey)

	e.acceptWaveform(stream, sherpaASRSampleRate, &samples[0], int32(len(samples)))
	runtime.KeepAlive(samples)
	e.decode(e.recognizer, stream)

	result := e.getResult(stream)
	if result == 0 {
		return "", fmt.Errorf("Sherpa-ONNX returned no Qwen3-ASR recognition result")
	}
	defer e.destroyResult(result)

	textPointer := *(*uintptr)(unsafe.Pointer(result))
	if textPointer == 0 {
		return "", nil
	}
	length := cStringLength(textPointer)
	if length == 0 {
		return "", nil
	}
	return unsafe.String((*byte)(unsafe.Pointer(textPointer)), length), nil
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

// Keep this helper available for unit tests that validate overlap handling
// against the previous streaming recognizer's segment behavior.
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
