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

const sherpaASRSampleRate = 16000

// sherpaASREngine owns a resident Sherpa-ONNX Parakeet TDT v3 offline
// recognizer. Each push-to-talk recording is submitted as one full waveform.
type sherpaASREngine struct {
	library    windows.Handle
	recognizer uintptr
	provider   string
	mu         sync.Mutex

	destroyRecognizer func(uintptr)
	createStream      func(uintptr) uintptr
	destroyStream     func(uintptr)
	acceptWaveform    func(uintptr, int32, *float32, int32)
	decode            func(uintptr, uintptr)
	getResult         func(uintptr) uintptr
	destroyResult     func(uintptr)
}

func newSherpaASREngine(
	libraryPath, encoderPath, decoderPath, joinerPath, tokensPath, provider string,
) (_ *sherpaASREngine, err error) {
	const (
		loadLibrarySearchDLLLoadDir  = 0x00000100
		loadLibrarySearchDefaultDirs = 0x00001000
	)
	library, err := windows.LoadLibraryEx(libraryPath, 0, loadLibrarySearchDLLLoadDir|loadLibrarySearchDefaultDirs)
	if err != nil {
		return nil, fmt.Errorf("load Sherpa-ONNX %s C API (%s): %w", provider, libraryPath, err)
	}

	engine := &sherpaASREngine{library: library, provider: provider}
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
	} {
		if err := bind(item.target, item.name); err != nil {
			return nil, err
		}
	}

	// Sherpa-ONNX v1.13.8 C ABI on Windows x64. These are byte offsets in
	// SherpaOnnxOfflineRecognizerConfig from the matching upstream c-api.h:
	//   feature sample_rate / feature_dim: 0 / 4
	//   transducer encoder / decoder / joiner: 8 / 16 / 24
	//   tokens / num_threads / provider / model_type: 104 / 112 / 120 / 128
	//   decoding_method: 528
	// Parakeet's model metadata sets its NeMo 128-bin feature configuration.
	storage := new([128]uintptr) // 1024 bytes; larger than the C config.
	base := unsafe.Pointer(&storage[0])
	writeI32 := func(offset uintptr, value int32) {
		*(*int32)(unsafe.Add(base, offset)) = value
	}
	writePtr := func(offset uintptr, value *byte) {
		*(*uintptr)(unsafe.Add(base, offset)) = uintptr(unsafe.Pointer(value))
	}

	encoderBytes := append([]byte(encoderPath), 0)
	decoderBytes := append([]byte(decoderPath), 0)
	joinerBytes := append([]byte(joinerPath), 0)
	tokensBytes := append([]byte(tokensPath), 0)
	providerBytes := append([]byte(provider), 0)
	modelTypeBytes := []byte("nemo_transducer\x00")
	greedyBytes := []byte("greedy_search\x00")
	threads := max(1, min(4, runtime.NumCPU()/2))

	writeI32(0, sherpaASRSampleRate)
	writeI32(4, 128)
	writeI32(112, int32(threads))
	writePtr(8, &encoderBytes[0])
	writePtr(16, &decoderBytes[0])
	writePtr(24, &joinerBytes[0])
	writePtr(104, &tokensBytes[0])
	writePtr(120, &providerBytes[0])
	writePtr(128, &modelTypeBytes[0])
	writePtr(528, &greedyBytes[0])

	engine.recognizer = createRecognizer((*byte)(base))
	runtime.KeepAlive(storage)
	runtime.KeepAlive(encoderBytes)
	runtime.KeepAlive(decoderBytes)
	runtime.KeepAlive(joinerBytes)
	runtime.KeepAlive(tokensBytes)
	runtime.KeepAlive(providerBytes)
	runtime.KeepAlive(modelTypeBytes)
	runtime.KeepAlive(greedyBytes)
	if engine.recognizer == 0 {
		return nil, fmt.Errorf("Sherpa-ONNX could not initialize Parakeet TDT v3 with provider %q; verify the runtime, GPU driver, and model files", provider)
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

	e.acceptWaveform(stream, sherpaASRSampleRate, &samples[0], int32(len(samples)))
	runtime.KeepAlive(samples)
	e.decode(e.recognizer, stream)

	result := e.getResult(stream)
	if result == 0 {
		return "", fmt.Errorf("Sherpa-ONNX returned no Parakeet TDT v3 recognition result")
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
	// The native result owns this buffer and is destroyed by the deferred
	// call above. Clone it before returning so callers never hold a Go string
	// backed by freed C memory.
	return strings.Clone(unsafe.String((*byte)(unsafe.Pointer(textPointer)), length)), nil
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
