//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

const (
	sherpaASRSampleRate              = 16000
	sherpaASRDecodingMethodOffset uintptr = 544 // Sherpa-ONNX v2.0.4 Windows x64 C ABI.
)

// sherpaASREngine owns a resident Sherpa-ONNX Rumble-2-Flash offline
// recognizer. Each push-to-talk recording is submitted as one full waveform.
type sherpaASREngine struct {
	library             windows.Handle
	cudaProvider        windows.Handle
	cudaDependencies    []windows.Handle
	dllDirectoryCookies []uintptr
	recognizer          uintptr
	provider            string
	mu                  sync.Mutex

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

// Keep this list aligned with ONNX Runtime's Windows CUDA/cuDNN preload
// list for CUDA 12 and cuDNN 9. cuBLAS-Lt must be loaded before cuBLAS.
var sherpaCUDADependencyDLLs = []string{
	"cublasLt64_12.dll",
	"cublas64_12.dll",
	"cufft64_11.dll",
	"cudart64_12.dll",
	"cudnn_engines_runtime_compiled64_9.dll",
	"cudnn_engines_precompiled64_9.dll",
	"cudnn_heuristic64_9.dll",
	"cudnn_ops64_9.dll",
	"cudnn_adv64_9.dll",
	"cudnn_graph64_9.dll",
	"cudnn64_9.dll",
	"cudnn_engines_tensor_ir64_9.dll",
}

func sherpaCUDADLLSearchDirs(runtimeDir string) []string {
	var candidates []string
	candidates = append(candidates, runtimeDir)
	candidates = append(candidates, filepath.SplitList(os.Getenv("PATH"))...)

	for _, key := range []string{"CUDA_PATH", "CUDA_PATH_V12_8", "CUDNN_PATH", "CUDNN_HOME"} {
		root := strings.TrimSpace(os.Getenv(key))
		if root == "" {
			continue
		}
		candidates = append(candidates, root, filepath.Join(root, "bin"))
	}

	// ONNX Runtime also supports NVIDIA's per-user Python packages and
	// PyTorch's Lib directory. Search their standard Windows install paths
	// without requiring Python to be installed or invoked.
	for _, root := range []string{os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA")} {
		if root == "" {
			continue
		}
		patterns := []string{
			filepath.Join(root, "Programs", "Python", "Python*", "Lib", "site-packages", "nvidia", "*", "bin"),
			filepath.Join(root, "Programs", "Python", "Python*", "Lib", "site-packages", "torch", "lib"),
			filepath.Join(root, "Python", "Python*", "site-packages", "nvidia", "*", "bin"),
			filepath.Join(root, "Python", "Python*", "site-packages", "torch", "lib"),
		}
		for _, pattern := range patterns {
			matches, _ := filepath.Glob(pattern)
			candidates = append(candidates, matches...)
		}
	}

	seen := make(map[string]bool)
	dirs := make([]string, 0, len(candidates))
	for _, dir := range candidates {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		key := strings.ToLower(filepath.Clean(dir))
		if seen[key] {
			continue
		}
		seen[key] = true
		dirs = append(dirs, dir)
	}
	return dirs
}

func findSherpaCUDADLL(name string, dirs []string) string {
	for _, dir := range dirs {
		candidate := filepath.Join(dir, name)
		if regularSpeechFile(candidate) {
			return candidate
		}
	}
	return ""
}

func missingSherpaCUDADependencies(dirs []string) []string {
	var missing []string
	for _, name := range sherpaCUDADependencyDLLs {
		if findSherpaCUDADLL(name, dirs) == "" {
			missing = append(missing, name)
		}
	}
	return missing
}

func checkSherpaCUDADependencies() error {
	missing := missingSherpaCUDADependencies(sherpaCUDADLLSearchDirs(""))
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf(
		"CUDA 12.8+ / cuDNN 9.x dependencies are not available (missing: %s)",
		strings.Join(missing, ", "),
	)
}

func releaseSherpaCUDAHandles(provider windows.Handle, dependencies []windows.Handle, cookies []uintptr) {
	if provider != 0 {
		_ = windows.FreeLibrary(provider)
	}
	for i := len(dependencies) - 1; i >= 0; i-- {
		if dependencies[i] != 0 {
			_ = windows.FreeLibrary(dependencies[i])
		}
	}
	for i := len(cookies) - 1; i >= 0; i-- {
		if cookies[i] != 0 {
			_ = windows.RemoveDllDirectory(cookies[i])
		}
	}
}

// prepareSherpaCUDAProvider preloads and keeps the CUDA/cuDNN dependencies
// resident before Sherpa enters ONNX Runtime. A missing DLL is returned as a
// normal Go error, allowing CPU fallback before a native C++ exception occurs.
func prepareSherpaCUDAProvider(runtimeDir string) (windows.Handle, []windows.Handle, []uintptr, error) {
	const (
		loadLibrarySearchDLLLoadDir  = 0x00000100
		loadLibrarySearchDefaultDirs = 0x00001000
	)
	dirs := sherpaCUDADLLSearchDirs(runtimeDir)
	var cookies []uintptr
	for _, dir := range dirs {
		path, err := windows.UTF16PtrFromString(dir)
		if err != nil {
			continue
		}
		cookie, err := windows.AddDllDirectory(path)
		if err == nil && cookie != 0 {
			cookies = append(cookies, cookie)
		}
	}

	var dependencies []windows.Handle
	cleanup := func() {
		releaseSherpaCUDAHandles(0, dependencies, cookies)
	}
	missing := missingSherpaCUDADependencies(dirs)
	if len(missing) > 0 {
		cleanup()
		return 0, nil, nil, fmt.Errorf(
			"CUDA execution provider is unavailable: missing %s. Install CUDA 12.8+ and cuDNN 9.x, or expose their DLL folders through PATH, CUDA_PATH, or CUDNN_PATH; CPU recognition will be used",
			strings.Join(missing, ", "),
		)
	}

	for _, name := range sherpaCUDADependencyDLLs {
		path := findSherpaCUDADLL(name, dirs)
		handle, err := windows.LoadLibraryEx(path, 0, loadLibrarySearchDLLLoadDir|loadLibrarySearchDefaultDirs)
		if err != nil {
			cleanup()
			return 0, nil, nil, fmt.Errorf("preload CUDA dependency %s: %w", name, err)
		}
		dependencies = append(dependencies, handle)
	}

	providerPath := filepath.Join(runtimeDir, "onnxruntime_providers_cuda.dll")
	provider, err := windows.LoadLibraryEx(providerPath, 0, loadLibrarySearchDLLLoadDir|loadLibrarySearchDefaultDirs)
	if err != nil {
		cleanup()
		return 0, nil, nil, fmt.Errorf("load ONNX Runtime CUDA provider (%s): %w", providerPath, err)
	}
	return provider, dependencies, cookies, nil
}

func newSherpaASREngine(
	libraryPath, convFrontendPath, encoderPath, decoderPath, tokenizerDir, provider string,
) (_ *sherpaASREngine, err error) {
	const (
		loadLibrarySearchDLLLoadDir  = 0x00000100
		loadLibrarySearchDefaultDirs = 0x00001000
	)

	engine := &sherpaASREngine{provider: provider}
	if provider == "cuda" {
		providerHandle, dependencies, cookies, err := prepareSherpaCUDAProvider(filepath.Dir(libraryPath))
		if err != nil {
			return nil, err
		}
		engine.cudaProvider = providerHandle
		engine.cudaDependencies = dependencies
		engine.dllDirectoryCookies = cookies
	}

	library, err := windows.LoadLibraryEx(libraryPath, 0, loadLibrarySearchDLLLoadDir|loadLibrarySearchDefaultDirs)
	if err != nil {
		releaseSherpaCUDAHandles(engine.cudaProvider, engine.cudaDependencies, engine.dllDirectoryCookies)
		return nil, fmt.Errorf("load Sherpa-ONNX %s C API (%s): %w", provider, libraryPath, err)
	}
	engine.library = library
	ok := false
	defer func() {
		if !ok {
			_ = windows.FreeLibrary(library)
			releaseSherpaCUDAHandles(engine.cudaProvider, engine.cudaDependencies, engine.dllDirectoryCookies)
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

	// Sherpa-ONNX v2.0.4 Windows x64 C ABI. Rumble-2-Flash uses the
	// Qwen3-ASR config layout. Offsets match the v2.0.4 c-api.h:
	// feature sample_rate/dim 0/4; model tokens 104, threads 112, provider 120;
	// qwen3_asr frontend 416, encoder 424, decoder 432, tokenizer 440,
	// max_total_len 448, max_new_tokens 452, temperature 456, top_p 460,
	// seed 464, hotwords 472; decoding_method 544.
	//
	// v2.x added w2v_bert_ctc and kaldi to OfflineModelConfig, moving
	// decoding_method from 528 to 544. Writing at the old v1.13.8 offset
	// overwrites lm_config.model with "greedy_search" and leaves the actual
	// decoding_method unset. The decoder currently defaults to greedy search,
	// but the LM config is corrupted and must remain zero-initialized.
	storage := new([256]uintptr) // 2048 bytes; zeroed and larger than the C config.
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
	providerBytes := append([]byte(provider), 0)
	greedyBytes := []byte("greedy_search\x00")
	emptyBytes := []byte{0}
	threads := max(1, min(4, runtime.NumCPU()/2))

	writeI32(0, sherpaASRSampleRate)
	writeI32(4, 128)
	writeI32(112, int32(threads))
	writePtr(120, &providerBytes[0])
	writePtr(416, &convFrontendBytes[0])
	writePtr(424, &encoderBytes[0])
	writePtr(432, &decoderBytes[0])
	writePtr(440, &tokenizerBytes[0])
	writeI32(448, 512)
	writeI32(452, 512)
	writeF32(456, 1e-6)
	writeF32(460, 0.8)
	writeI32(464, 42)
	writePtr(472, &emptyBytes[0])
	writePtr(sherpaASRDecodingMethodOffset, &greedyBytes[0])

	engine.recognizer = createRecognizer((*byte)(base))
	runtime.KeepAlive(storage)
	runtime.KeepAlive(convFrontendBytes)
	runtime.KeepAlive(encoderBytes)
	runtime.KeepAlive(decoderBytes)
	runtime.KeepAlive(tokenizerBytes)
	runtime.KeepAlive(providerBytes)
	runtime.KeepAlive(greedyBytes)
	runtime.KeepAlive(emptyBytes)
	if engine.recognizer == 0 {
		return nil, fmt.Errorf("Sherpa-ONNX could not initialize Rumble-2-Flash with provider %q; verify the runtime, GPU driver, and model files", provider)
	}

	ok = true
	return engine, nil
}

// sherpaASRLanguageName maps the UI's BCP-47 locale values to the language
// names expected by Rumble-2-Flash. An empty value keeps auto-detection.
func sherpaASRLanguageName(locale string) string {
	switch strings.ToLower(strings.TrimSpace(locale)) {
	case "hu", "hu-hu", "hungarian":
		return "Hungarian"
	case "en", "en-us", "en-gb", "english":
		return "English"
	default:
		return ""
	}
}

func (e *sherpaASREngine) Transcribe(samples []float32, language string) (string, error) {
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

	if language = strings.TrimSpace(language); language != "" {
		languageKey := []byte("language\x00")
		languageValue := append([]byte(language), 0)
		e.setOption(stream, &languageKey[0], &languageValue[0])
		runtime.KeepAlive(languageKey)
		runtime.KeepAlive(languageValue)
		appliedLanguage := e.getOption(stream, &languageKey[0])
		if appliedLanguage == 0 {
			return "", fmt.Errorf("Sherpa-ONNX did not retain the forced %s language option", language)
		}
		appliedLength := cStringLength(appliedLanguage)
		if appliedLength == 0 || !strings.EqualFold(
			unsafe.String((*byte)(unsafe.Pointer(appliedLanguage)), appliedLength),
			language,
		) {
			return "", fmt.Errorf("Sherpa-ONNX language option mismatch; expected %q", language)
		}
		runtime.KeepAlive(languageKey)
	}

	e.acceptWaveform(stream, sherpaASRSampleRate, &samples[0], int32(len(samples)))
	runtime.KeepAlive(samples)
	e.decode(e.recognizer, stream)

	result := e.getResult(stream)
	if result == 0 {
		return "", fmt.Errorf("Sherpa-ONNX returned no Rumble-2-Flash recognition result")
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
	releaseSherpaCUDAHandles(e.cudaProvider, e.cudaDependencies, e.dllDirectoryCookies)
	e.cudaProvider = 0
	e.cudaDependencies = nil
	e.dllDirectoryCookies = nil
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
