//go:build windows

package main

import (
	"fmt"
	"runtime"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

type sherpaVitsModelConfigPrefix struct {
	Model       *byte
	Lexicon     *byte
	Tokens      *byte
	DataDir     *byte
	NoiseScale  float32
	NoiseScaleW float32
	LengthScale float32
	_           uint32
	DictDir     *byte
}

type sherpaOfflineTTSModelConfigPrefix struct {
	Vits       sherpaVitsModelConfigPrefix
	NumThreads int32
	Debug      int32
	Provider   *byte
}

type sherpaGenerationConfig struct {
	SilenceScale        float32
	Speed               float32
	SID                 int32
	_                   uint32
	ReferenceAudio      uintptr
	ReferenceAudioLen   int32
	ReferenceSampleRate int32
	ReferenceText       uintptr
	NumSteps            int32
	_2                  uint32
	Extra               uintptr
}

type sherpaGeneratedAudio struct {
	Samples    uintptr
	N          int32
	SampleRate int32
}

type sherpaTTSEngine struct {
	library windows.Handle
	handle  uintptr

	destroy      func(uintptr)
	generate     func(uintptr, *byte, *sherpaGenerationConfig, uintptr, uintptr) uintptr
	destroyAudio func(uintptr)
}

func newSherpaTTSEngine(libraryPath, modelPath, tokensPath, dataDir string) (_ *sherpaTTSEngine, err error) {
	const (
		loadLibrarySearchDLLLoadDir   = 0x00000100
		loadLibrarySearchDefaultDirs  = 0x00001000
	)
	library, err := windows.LoadLibraryEx(
		libraryPath,
		0,
		loadLibrarySearchDLLLoadDir|loadLibrarySearchDefaultDirs,
	)
	if err != nil {
		return nil, fmt.Errorf("load Sherpa-ONNX C API (%s): %w", libraryPath, err)
	}

	engine := &sherpaTTSEngine{library: library}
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

	var create func(*byte) uintptr
	if err := bind(&create, "SherpaOnnxCreateOfflineTts"); err != nil {
		return nil, err
	}
	if err := bind(&engine.destroy, "SherpaOnnxDestroyOfflineTts"); err != nil {
		return nil, err
	}
	if err := bind(&engine.generate, "SherpaOnnxOfflineTtsGenerateWithConfig"); err != nil {
		return nil, err
	}
	if err := bind(&engine.destroyAudio, "SherpaOnnxDestroyOfflineTtsGeneratedAudio"); err != nil {
		return nil, err
	}

	// Sherpa-ONNX v1.13.8 C layout. The remaining model families and
	// optional outer config fields stay zeroed; only the VITS model is set.
	storage := new([512]uintptr)
	config := (*sherpaOfflineTTSModelConfigPrefix)(unsafe.Pointer(&storage[0]))
	cStrings := [][]byte{
		append([]byte(modelPath), 0),
		append([]byte(tokensPath), 0),
		append([]byte(dataDir), 0),
		append([]byte("cpu"), 0),
	}
	config.Vits.Model = &cStrings[0][0]
	config.Vits.Tokens = &cStrings[1][0]
	config.Vits.DataDir = &cStrings[2][0]
	config.Vits.NoiseScale = 0.667
	config.Vits.NoiseScaleW = 0.8
	config.Vits.LengthScale = 1.0
	config.NumThreads = int32(max(1, runtime.NumCPU()/2))
	config.Provider = &cStrings[3][0]

	engine.handle = create((*byte)(unsafe.Pointer(&storage[0])))
	runtime.KeepAlive(cStrings)
	runtime.KeepAlive(storage)
	if engine.handle == 0 {
		return nil, fmt.Errorf("Sherpa-ONNX could not initialize the selected VITS voice")
	}

	ok = true
	return engine, nil
}

func (e *sherpaTTSEngine) Generate(text string) ([]float32, int, error) {
	if e == nil || e.handle == 0 {
		return nil, 0, fmt.Errorf("speech synthesis model is not loaded")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, 0, nil
	}

	config := sherpaGenerationConfig{
		SilenceScale: 0.2,
		Speed:        1,
		SID:          0,
	}
	textBytes := append([]byte(text), 0)
	audioHandle := e.generate(e.handle, &textBytes[0], &config, 0, 0)
	runtime.KeepAlive(textBytes)
	runtime.KeepAlive(config)
	if audioHandle == 0 {
		return nil, 0, fmt.Errorf("Sherpa-ONNX failed to synthesize speech")
	}
	defer e.destroyAudio(audioHandle)

	audio := (*sherpaGeneratedAudio)(unsafe.Pointer(audioHandle))
	if audio.Samples == 0 || audio.N <= 0 || audio.SampleRate < 8000 {
		return nil, 0, fmt.Errorf("Sherpa-ONNX returned invalid audio")
	}
	n := int(audio.N)
	nativeSamples := unsafe.Slice((*float32)(unsafe.Pointer(audio.Samples)), n)
	samples := append([]float32(nil), nativeSamples...)
	return samples, int(audio.SampleRate), nil
}

func (e *sherpaTTSEngine) Close() {
	if e == nil {
		return
	}
	if e.handle != 0 && e.destroy != nil {
		e.destroy(e.handle)
		e.handle = 0
	}
	if e.library != 0 {
		_ = windows.FreeLibrary(e.library)
		e.library = 0
	}
}
