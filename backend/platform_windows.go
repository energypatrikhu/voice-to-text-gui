//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/gen2brain/wasapi"
	"github.com/rpdg/winput/hid"
	"golang.org/x/sys/windows"
)

const (
	vkBack      = 0x08
	vkTab       = 0x09
	vkReturn    = 0x0D
	vkShift     = 0x10
	vkControl   = 0x11
	vkMenu      = 0x12
	vkCapital   = 0x14
	vkEscape    = 0x1B
	vkSpace     = 0x20
	vkPrior     = 0x21
	vkNext      = 0x22
	vkEnd       = 0x23
	vkHome      = 0x24
	vkLeft      = 0x25
	vkUp        = 0x26
	vkRight     = 0x27
	vkDown      = 0x28
	vkInsert    = 0x2D
	vkDelete    = 0x2E
	vkLWin      = 0x5B
	vkRWin      = 0x5C
	vkNumpad0   = 0x60
	vkNumpad9   = 0x69
	vkF1        = 0x70
	vkF12       = 0x7B
	vkA         = 0x41
	vkZ         = 0x5A
	vk0         = 0x30
	vk9         = 0x39
	vkLShift    = 0xA0
	vkRShift    = 0xA1
	vkLControl  = 0xA2
	vkRControl  = 0xA3
	vkLMenu     = 0xA4
	vkRMenu     = 0xA5

	keyeventKeyup    = 0x0002
	keyeventUnicode  = 0x0004
	mapVKToVSCEx     = 4
	maxRecordingTime = 5 * time.Minute
)

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")
	procGetKeyboardState         = user32.NewProc("GetKeyboardState")
	procGetKeyboardLayout        = user32.NewProc("GetKeyboardLayout")
	procVkKeyScanEx              = user32.NewProc("VkKeyScanExW")
	procMapVirtualKeyEx          = user32.NewProc("MapVirtualKeyExW")
	procToUnicodeEx              = user32.NewProc("ToUnicodeEx")
	procSendInput                = user32.NewProc("SendInput")
	kernel32                     = windows.NewLazySystemDLL("kernel32.dll")
)

type keyboardInput struct {
	VK    uint16
	Scan  uint16
	Flags uint32
	Time  uint32
	Extra uintptr
}

// INPUT is 40 bytes on Windows x64. The 32-byte union storage also covers
// MOUSEINPUT, which is the largest member of the native INPUT union.
type winInput struct {
	Type uint32
	_    uint32
	Data [32]byte
}

type windowsPlatform struct {
	service *DesktopService

	mu                sync.Mutex
	outputMu          sync.Mutex
	ttsMu             sync.Mutex
	speechRefreshMu   sync.Mutex
	speechClosed      atomic.Bool
	ttsEngine         *sherpaTTSEngine
	ttsModelKey       string
	asrMu             sync.Mutex
	asrEngine         *whisperASREngine
	asrModelKey       string
	interceptionActive bool
	cancel            context.CancelFunc
	keys             chan keyboardHookEvent
	mice             chan mouseHookEvent
	hooks            *windowsInputHooks
	pressed          map[string]bool
	active           bool
	recording        *wasapi.Stream
	audio            []float32
	outputPrefix     string
	lastActiveKeys   string
}

func newPlatformRuntime(s *DesktopService) platformRuntime {
	return &windowsPlatform{
		service: s,
		pressed: make(map[string]bool),
	}
}

func (p *windowsPlatform) Start() error {
	p.mu.Lock()
	if p.active {
		p.mu.Unlock()
		return nil
	}
	p.active = true
	p.keys = make(chan keyboardHookEvent, 4096)
	p.mice = make(chan mouseHookEvent, 1024)
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.mu.Unlock()

	hooks, err := startWindowsInputHooks(p.keys, p.mice)
	if err != nil {
		cancel()
		p.mu.Lock()
		p.active = false
		p.cancel = nil
		p.mu.Unlock()
		return fmt.Errorf("install global keyboard/mouse hooks: %w", err)
	}

	p.mu.Lock()
	p.hooks = hooks
	p.mu.Unlock()
	go p.inputLoop(ctx)

	if boolValue(nestedMap(p.service.configSnapshot(), "others")["useInterception"]) {
		if err := p.SetInterception(true); err != nil {
			p.service.log("Interception is enabled in settings, but could not be initialized. Falling back to SendInput: "+err.Error(), "Warning", false)
		} else {
			p.service.log("Interception keyboard backend initialized", "Info", false)
		}
	}
	p.service.log("Global keyboard and mouse hooks installed", "Info", false)
	go p.prepareSpeechAssets(true)
	return nil
}

func (p *windowsPlatform) Close() {
	p.speechClosed.Store(true)
	p.mu.Lock()
	cancel := p.cancel
	hooks := p.hooks
	p.active = false
	p.hooks = nil
	p.cancel = nil
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if hooks != nil {
		hooks.Close()
	}
	p.stopRecording(true)
	if err := p.SetInterception(false); err != nil {
		p.service.log("Interception shutdown failed: "+err.Error(), "Warning", false)
	}
	p.closeSpeechModels()
}

func (p *windowsPlatform) InterceptionDriverInstalled() bool {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	driverDir := filepath.Join(root, "System32", "drivers")
	for _, name := range []string{"keyboard.sys", "mouse.sys"} {
		info, err := os.Stat(filepath.Join(driverDir, name))
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func (p *windowsPlatform) InterceptionActive() bool {
	p.outputMu.Lock()
	defer p.outputMu.Unlock()
	return p.interceptionActive
}

func (p *windowsPlatform) SetInterception(enabled bool) error {
	p.outputMu.Lock()
	defer p.outputMu.Unlock()

	if !enabled {
		if !p.interceptionActive {
			return nil
		}
		err := hid.Close()
		p.interceptionActive = false
		return err
	}
	if p.interceptionActive {
		return nil
	}
	if !p.InterceptionDriverInstalled() {
		return fmt.Errorf("Interception keyboard.sys/mouse.sys driver files were not found in the Windows drivers directory")
	}

	dllPath, err := p.findInterceptionDLL()
	if err != nil {
		return err
	}
	hid.SetLibraryPath(dllPath)
	if err := hid.Init(); err != nil {
		return fmt.Errorf("initialize Interception driver through %s: %w", dllPath, err)
	}
	p.interceptionActive = true
	return nil
}

func (p *windowsPlatform) findInterceptionDLL() (string, error) {
	// The DLL is embedded in the executable. Extract it to the app's writable
	// per-user runtime directory because the Interception package loads it by path.
	dllPath := filepath.Join(p.service.dataDir, "runtime", "interception.dll")
	if err := os.MkdirAll(filepath.Dir(dllPath), 0o700); err != nil {
		return "", fmt.Errorf("create Interception runtime directory: %w", err)
	}

	if existing, err := os.ReadFile(dllPath); err == nil && bytes.Equal(existing, bundledInterceptionDLL) {
		return filepath.Abs(dllPath)
	}

	tempPath := dllPath + ".tmp"
	if err := os.WriteFile(tempPath, bundledInterceptionDLL, 0o600); err != nil {
		return "", fmt.Errorf("extract bundled interception.dll: %w", err)
	}
	if err := os.Rename(tempPath, dllPath); err != nil {
		_ = os.Remove(dllPath)
		if retryErr := os.Rename(tempPath, dllPath); retryErr != nil {
			_ = os.Remove(tempPath)
			return "", fmt.Errorf("install bundled interception.dll: %w", errors.Join(err, retryErr))
		}
	}
	return filepath.Abs(dllPath)
}


func (p *windowsPlatform) inputLoop(ctx context.Context) {
	var wasMatched bool
	var autoReleaseTimer *time.Timer

	for {
		select {
		case <-ctx.Done():
			if autoReleaseTimer != nil {
				autoReleaseTimer.Stop()
			}
			return
		case event := <-p.keys:
			key := keyName(event.VKCode, event.ScanCode)
			switch event.Message {
			case wmKeyDown, wmSysKeyDown:
				p.handleInput(key, true, &wasMatched, &autoReleaseTimer)
			case wmKeyUp, wmSysKeyUp:
				p.handleInput(key, false, &wasMatched, &autoReleaseTimer)
			}
		case event := <-p.mice:
			key, down, ok := mouseKey(event)
			if ok {
				p.handleInput(key, down, &wasMatched, &autoReleaseTimer)
			}
		}
	}
}

func (p *windowsPlatform) handleInput(key string, down bool, wasMatched *bool, timer **time.Timer) {
	p.mu.Lock()
	previous := p.pressed[key]
	if previous == down {
		p.mu.Unlock()
		return
	}
	p.pressed[key] = down

	pressed := make(map[string]bool, len(p.pressed))
	for name, state := range p.pressed {
		if state {
			pressed[name] = true
		}
	}
	active := p.recording != nil
	p.mu.Unlock()

	config := p.service.configSnapshot()
	p.logActiveKeys(config, pressed)

	if key == "escape" && down {
		if active {
			p.stopRecording(true)
		}
		return
	}

	input := nestedMap(config, "input")
	matched, prefix := matchShortcut(input, pressed)
	edge := matched && !*wasMatched
	*wasMatched = matched

	if edge {
		p.logMatchedShortcut(pressed)
	}
	hold := boolValue(input["holdToActivate"])
	if hold {
		if edge {
			if !p.allowedWindow(config) {
				p.service.log("Activation shortcut ignored: foreground window is not in the allow list ("+p.ActiveWindowName()+")", "Warning", false)
				// Retry eligibility on the next input event while the shortcut
				// remains held, rather than permanently consuming this press.
				*wasMatched = false
				return
			}
			p.startRecording(prefix)
		} else if !matched && active {
			p.stopRecording(false)
		}
		return
	}

	if !edge {
		return
	}

	if active {
		p.stopRecording(false)
		if *timer != nil {
			(*timer).Stop()
			*timer = nil
		}
		return
	}

	if !p.allowedWindow(config) {
		p.service.log("Activation shortcut ignored: foreground window is not in the allow list ("+p.ActiveWindowName()+")", "Warning", false)
		*wasMatched = false
		return
	}

	p.startRecording(prefix)
	autoRelease := nestedMap(input, "autoRelease")
	if boolValue(autoRelease["enabled"]) {
		if *timer != nil {
			(*timer).Stop()
		}
		seconds := numberValue(autoRelease["releaseTime"], 60)
		*timer = time.AfterFunc(time.Duration(seconds*float64(time.Second)), func() {
			p.stopRecording(false)
		})
	}
}

func (p *windowsPlatform) logMatchedShortcut(pressed map[string]bool) {
	keys := make([]string, 0, len(pressed))
	for key := range pressed {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	p.service.log("Activation shortcut matched: "+strings.Join(keys, " + "), "Info", false)
}

func (p *windowsPlatform) RefreshSpeechModels() {
	if p.speechClosed.Load() {
		return
	}
	go p.prepareSpeechAssets(false)
}

func (p *windowsPlatform) ensureTTSEngine(language string) error {
	libraryPath, model, tokens, dataDir, err := ensureSherpaAssets(p.service.dataDir, language, func(message string) {
		p.service.log("Speech assets: "+message, "Info", false)
	})
	if err != nil {
		return err
	}

	modelEnv, tokensEnv, dataEnv := "VOICE_TO_TEXT_TTS_MODEL_HU", "VOICE_TO_TEXT_TTS_TOKENS_HU", "VOICE_TO_TEXT_TTS_DATA_HU"
	if strings.HasPrefix(strings.ToLower(language), "en") {
		modelEnv, tokensEnv, dataEnv = "VOICE_TO_TEXT_TTS_MODEL_EN", "VOICE_TO_TEXT_TTS_TOKENS_EN", "VOICE_TO_TEXT_TTS_DATA_EN"
	}
	if override := os.Getenv("VOICE_TO_TEXT_TTS_DLL"); override != "" {
		libraryPath = override
	}
	if override := os.Getenv(modelEnv); override != "" {
		model = override
	}
	if override := os.Getenv(tokensEnv); override != "" {
		tokens = override
	}
	if override := os.Getenv(dataEnv); override != "" {
		dataDir = override
	}

	if p.speechClosed.Load() {
		return fmt.Errorf("speech runtime is shutting down")
	}
	key := strings.Join([]string{libraryPath, model, tokens, dataDir}, "|")
	p.ttsMu.Lock()
	defer p.ttsMu.Unlock()
	if p.ttsEngine != nil && p.ttsModelKey == key {
		return nil
	}
	if p.ttsEngine != nil {
		p.ttsEngine.Close()
		p.ttsEngine = nil
		p.ttsModelKey = ""
	}
	engine, err := newSherpaTTSEngine(libraryPath, model, tokens, dataDir)
	if err != nil {
		return err
	}
	p.ttsEngine = engine
	p.ttsModelKey = key
	return nil
}

func (p *windowsPlatform) releaseTTSEngine() {
	p.ttsMu.Lock()
	defer p.ttsMu.Unlock()
	if p.ttsEngine != nil {
		p.ttsEngine.Close()
		p.ttsEngine = nil
		p.ttsModelKey = ""
	}
}

func (p *windowsPlatform) closeSpeechModels() {
	p.releaseASREngine()
	p.releaseTTSEngine()
}

func (p *windowsPlatform) logActiveKeys(config map[string]any, pressed map[string]bool) {
	if !boolValue(nestedMap(config, "others")["showActiveButtons"]) {
		return
	}

	var keys []string
	for key := range pressed {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	current := strings.Join(keys, ", ")

	p.mu.Lock()
	changed := current != p.lastActiveKeys
	if changed {
		p.lastActiveKeys = current
	}
	p.mu.Unlock()

	if changed {
		p.service.log("Active buttons: "+current, "Info", true)
	}
}

func (p *windowsPlatform) allowedWindow(config map[string]any) bool {
	allowList := nestedMap(config, "windowAllowList")
	if !boolValue(allowList["enabled"]) {
		return true
	}

	name := strings.ToLower(p.ActiveWindowName())
	windowsList, _ := allowList["windows"].([]any)
	for _, item := range windowsList {
		if strings.EqualFold(strings.TrimSpace(fmt.Sprint(item)), name) {
			return true
		}
	}
	return false
}

func matchShortcut(input map[string]any, pressed map[string]bool) (bool, string) {
	shortcuts, _ := input["keyboardShortcuts"].([]any)
	for _, item := range shortcuts {
		entry := asMap(item)
		keys, _ := entry["shortcut"].([]any)
		if len(keys) == 0 {
			continue
		}

		match := true
		for _, key := range keys {
			if !pressed[fmt.Sprint(key)] {
				match = false
				break
			}
		}
		if match {
			prefix := ""
			if entry["outputPrefix"] != nil {
				prefix = fmt.Sprint(entry["outputPrefix"])
			}
			return true, prefix
		}
	}
	return false, ""
}

func mouseKey(event mouseHookEvent) (string, bool, bool) {
	switch event.Message {
	case 0x0201:
		return "mouse1", true, true
	case 0x0202:
		return "mouse1", false, true
	case 0x0204:
		return "mouse2", true, true
	case 0x0205:
		return "mouse2", false, true
	case 0x0207: // WM_MBUTTONDOWN
		return "mouse3", true, true
	case 0x0208: // WM_MBUTTONUP
		return "mouse3", false, true
	case 0x020B: // WM_XBUTTONDOWN
		button := event.MouseData >> 16
		if button == 1 {
			return "mouse4", true, true
		}
		if button == 2 {
			return "mouse5", true, true
		}
	case 0x020C: // WM_XBUTTONUP
		button := event.MouseData >> 16
		if button == 1 {
			return "mouse4", false, true
		}
		if button == 2 {
			return "mouse5", false, true
		}
	}
	return "", false, false
}

func (p *windowsPlatform) startRecording(prefix string) {
	p.mu.Lock()
	if p.recording != nil {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()

	stream, err := wasapi.OpenCapture("", wasapi.Config{
		Rate: 16000, Channels: 1, Format: wasapi.F32, Buffer: 40 * time.Millisecond,
	})
	if err != nil {
		p.service.log("Microphone open failed: "+err.Error(), "Error", false)
		return
	}
	if err := stream.Start(); err != nil {
		_ = stream.Close()
		p.service.log("Microphone start failed: "+err.Error(), "Error", false)
		return
	}

	p.mu.Lock()
	if p.recording != nil {
		p.mu.Unlock()
		_ = stream.Close()
		return
	}
	p.recording = stream
	p.audio = nil
	p.outputPrefix = prefix
	p.mu.Unlock()

	p.service.log("Speech recognition started", "Info", false)
	p.service.playActivationSound()
	go p.captureLoop(stream)
}

func (p *windowsPlatform) captureLoop(stream *wasapi.Stream) {
	buf := make([]byte, 16000*4/10)
	maxSamples := int(maxRecordingTime.Seconds() * 16000)

	for {
		n, err := stream.Read(buf)
		if err != nil {
			return
		}

		p.mu.Lock()
		if p.recording != stream {
			p.mu.Unlock()
			return
		}
		for i := 0; i+3 < n; i += 4 {
			p.audio = append(p.audio, math.Float32frombits(binary.LittleEndian.Uint32(buf[i:i+4])))
		}
		reachedLimit := len(p.audio) >= maxSamples
		p.mu.Unlock()

		if reachedLimit {
			p.service.log("Recording reached the five-minute limit", "Warning", false)
			p.stopRecording(false)
			return
		}
	}
}

func (p *windowsPlatform) stopRecording(cancel bool) {
	p.mu.Lock()
	stream := p.recording
	p.recording = nil
	audio := append([]float32(nil), p.audio...)
	p.audio = nil
	prefix := p.outputPrefix
	p.outputPrefix = ""
	p.mu.Unlock()

	if stream == nil {
		return
	}

	_ = stream.Stop()
	_ = stream.Close()
	p.service.playActivationSound()

	if cancel {
		p.service.log("Speech recording cancelled", "Info", false)
		return
	}
	audioDuration := time.Duration(len(audio)) * time.Second / 16000
	p.service.log(fmt.Sprintf("Speech recording captured: %.1fs", audioDuration.Seconds()), "Info", false)
	go p.transcribe(audio, prefix)
}

func (p *windowsPlatform) transcribe(audio []float32, prefix string) {
	if len(audio) < 4000 {
		p.service.log("Recording too short (keep the activation shortcut held longer or use toggle mode)", "Warning", false)
		return
	}
	audioDuration := time.Duration(len(audio)) * time.Second / sherpaASRSampleRate
	recognitionConfig := nestedMap(p.service.configSnapshot(), "speechRecognition")
	language := whisperASRLanguageCode(stringValue(recognitionConfig["language"]))
	transcriptionStarted := time.Now()
	transcript, err := p.transcribeWithWhisper(audio, language)
	if err != nil {
		p.service.log("Whisper.cpp transcription failed: "+err.Error(), "Error", false)
		return
	}
	transcript = strings.TrimSpace(transcript)
	transcriptionDuration := time.Since(transcriptionStarted)
	realTimeFactor := 0.0
	if audioDuration > 0 {
		realTimeFactor = transcriptionDuration.Seconds() / audioDuration.Seconds()
	}
	p.service.log(fmt.Sprintf(
		"Speech recognition completed in %.2fs for %.1fs of audio (%.2fx real-time, language=%s)",
		transcriptionDuration.Seconds(), audioDuration.Seconds(), realTimeFactor, language,
	), "Info", false)
	if transcript == "" {
		peak, rms := speechSignalLevels(audio)
		p.service.log(
			fmt.Sprintf("Whisper.cpp returned no text for %.1fs of audio (peak=%.4f, RMS=%.4f)", audioDuration.Seconds(), peak, rms),
			"Warning",
			false,
		)
		return
	}
	p.service.log(fmt.Sprintf("Whisper.cpp produced a transcript (%d characters)", len([]rune(transcript))), "Info", false)
	p.service.processTranscript(transcript, prefix)
}

func speechSignalLevels(samples []float32) (peak, rms float64) {
	if len(samples) == 0 {
		return 0, 0
	}
	var sumSquares float64
	var valid int
	for _, sample := range samples {
		value := float64(sample)
		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		absolute := math.Abs(value)
		if absolute > peak {
			peak = absolute
		}
		sumSquares += value * value
		valid++
	}
	if valid > 0 {
		rms = math.Sqrt(sumSquares / float64(valid))
	}
	return peak, rms
}

func writeWAV(path string, samples []float32, rate int) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()

	dataSize := uint32(len(samples) * 2)
	wav := make([]byte, 44+len(samples)*2)
	copy(wav[0:4], "RIFF")
	binary.LittleEndian.PutUint32(wav[4:8], 36+dataSize)
	copy(wav[8:12], "WAVE")
	copy(wav[12:16], "fmt ")
	binary.LittleEndian.PutUint32(wav[16:20], 16)
	binary.LittleEndian.PutUint16(wav[20:22], 1)
	binary.LittleEndian.PutUint16(wav[22:24], 1)
	binary.LittleEndian.PutUint32(wav[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(wav[28:32], uint32(rate*2))
	binary.LittleEndian.PutUint16(wav[32:34], 2)
	binary.LittleEndian.PutUint16(wav[34:36], 16)
	copy(wav[36:40], "data")
	binary.LittleEndian.PutUint32(wav[40:44], dataSize)

	for i, sample := range samples {
		value := int16(max(-1, min(1, float64(sample))) * 32767)
		binary.LittleEndian.PutUint16(wav[44+i*2:], uint16(value))
	}
	_, err = file.Write(wav)
	return err
}

func foregroundWindowKeyboardLayout() (uintptr, error) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return 0, fmt.Errorf("there is no foreground window to resolve its keyboard layout")
	}

	var pid uint32
	threadID, _, _ := procGetWindowThreadProcessId.Call(
		hwnd,
		uintptr(unsafe.Pointer(&pid)),
	)
	if threadID == 0 {
		return 0, fmt.Errorf("could not resolve the foreground window thread")
	}
	layout, _, _ := procGetKeyboardLayout.Call(threadID)
	if layout == 0 {
		return 0, fmt.Errorf("could not resolve the foreground window keyboard layout")
	}
	return layout, nil
}

// interceptionStrokesForForegroundRune asks Windows how the foreground
// window's active keyboard layout produces this Unicode character. This avoids
// assuming that every machine uses the Hungarian scan-code arrangement.
func interceptionStrokesForForegroundRune(char rune) ([]uint16, error) {
	switch char {
	case '\n', '\r':
		return []uint16{0x1C}, nil
	case '\t':
		return []uint16{0x0F}, nil
	}
	if char < 0x20 || char > 0xFFFF || (char >= 0xD800 && char <= 0xDFFF) {
		return nil, fmt.Errorf("character %q is not directly representable by a keyboard key", char)
	}

	layout, err := foregroundWindowKeyboardLayout()
	if err != nil {
		return nil, err
	}

	packed, _, _ := procVkKeyScanEx.Call(uintptr(uint16(char)), layout)
	keyInfo := int16(uint16(packed))
	if keyInfo == -1 {
		return nil, fmt.Errorf("character %q is not present in the foreground keyboard layout", char)
	}
	vk := uint16(keyInfo) & 0x00FF
	modifiers := uint16(uint16(keyInfo) >> 8)

	mappedScan, _, _ := procMapVirtualKeyEx.Call(uintptr(vk), mapVKToVSCEx, layout)
	if mappedScan == 0 {
		return nil, fmt.Errorf("Windows returned no scan code for character %q", char)
	}
	scanCode := uint32(mappedScan)

	// Verify the key/modifier combination emits exactly the requested rune.
	// Negative ToUnicodeEx results indicate a dead key; those use Unicode input
	// instead, so an accent can never leak into the following character.
	var keyState [256]byte
	if modifiers&0x01 != 0 {
		keyState[vkShift] = 0x80
	}
	if modifiers&0x02 != 0 {
		keyState[vkControl] = 0x80
		keyState[vkLControl] = 0x80
	}
	if modifiers&0x04 != 0 {
		keyState[vkMenu] = 0x80
		if modifiers&0x02 != 0 {
			keyState[vkRMenu] = 0x80
		}
	}
	var translated [8]uint16
	count, _, _ := procToUnicodeEx.Call(
		uintptr(vk),
		uintptr(scanCode&0xFF),
		uintptr(unsafe.Pointer(&keyState[0])),
		uintptr(unsafe.Pointer(&translated[0])),
		uintptr(len(translated)),
		0x04, // Do not mutate the calling thread's keyboard state (Windows 10 1607+).
		layout,
	)
	if int32(count) != 1 || windows.UTF16ToString(translated[:1]) != string(char) {
		return nil, fmt.Errorf("character %q requires a dead-key or composed sequence in the foreground layout", char)
	}

	return interceptionStrokesForLayout(scanCode, modifiers)
}

func (p *windowsPlatform) TypeText(text string, delay time.Duration) error {
	if text == "" {
		return nil
	}

	p.outputMu.Lock()
	defer p.outputMu.Unlock()

	if !p.interceptionActive {
		return sendUnicodeText(text, delay)
	}

	runes := []rune(text)
	for i := 0; i < len(runes); {
		strokes, mapErr := interceptionStrokesForForegroundRune(runes[i])
		if mapErr == nil {
			if err := sendInterceptionStrokes(strokes, delay, delay); err != nil {
				return err
			}
			i++
			continue
		}

		// Use Unicode SendInput for characters the active target layout cannot
		// emit directly (including dead-key compositions and non-BMP characters).
		start := i
		for i < len(runes) {
			if _, err := interceptionStrokesForForegroundRune(runes[i]); err == nil {
				break
			}
			i++
		}
		segment := string(runes[start:i])
		if err := sendUnicodeText(segment, delay); err != nil {
			return errors.Join(
				fmt.Errorf("Interception cannot represent %q using the foreground keyboard layout: %w", segment, mapErr),
				fmt.Errorf("Windows Unicode SendInput failed: %w", err),
			)
		}
		p.service.log(
			fmt.Sprintf("Used Unicode SendInput for %d character(s) not directly representable by the foreground keyboard layout", i-start),
			"Info",
			false,
		)
	}
	return nil
}

// unicodeKeyboardInputs builds the same UTF-16 key-down/key-up pairs as the
// legacy Electron Keysender implementation. The full string is kept in one
// INPUT array, including complete surrogate pairs for non-BMP characters.
func unicodeKeyboardInputs(text string) []keyboardInput {
	if text == "" {
		return nil
	}
	units := utf16.Encode([]rune(text))
	inputs := make([]keyboardInput, 0, len(units)*2)
	for _, unit := range units {
		inputs = append(inputs,
			keyboardInput{Scan: unit, Flags: keyeventUnicode},
			keyboardInput{Scan: unit, Flags: keyeventUnicode | keyeventKeyup},
		)
	}
	return inputs
}

// sendUnicodeText sends one batched SendInput request when animation is off.
// With a typing delay, it preserves the configured per-character cadence.
func sendUnicodeText(text string, delay time.Duration) error {
	if text == "" {
		return nil
	}
	if delay <= 0 {
		return sendKeyboardInputs(unicodeKeyboardInputs(text))
	}
	for _, character := range text {
		if err := sendKeyboardInputs(unicodeKeyboardInputs(string(character))); err != nil {
			return fmt.Errorf("send Unicode character U+%04X: %w", character, err)
		}
		time.Sleep(delay)
	}
	return nil
}

// sendInterceptionStrokes mirrors node-hardware: press every stroke in the
// sequence, then release every stroke in the same order. Modifier sequences
// therefore keep Shift/AltGr held while the character key is pressed.
func sendInterceptionStrokes(strokes []uint16, delayAfterPress, delayAfterRelease time.Duration) error {
	if len(strokes) == 0 {
		return nil
	}

	pressed := make([]uint16, 0, len(strokes))
	for _, key := range strokes {
		if err := hid.KeyDown(key); err != nil {
			var cleanupErr error
			for i := len(pressed) - 1; i >= 0; i-- {
				cleanupErr = errors.Join(cleanupErr, hid.KeyUp(pressed[i]))
			}
			return errors.Join(fmt.Errorf("Interception key-down 0x%04X: %w", key, err), cleanupErr)
		}
		pressed = append(pressed, key)
	}
	if delayAfterPress > 0 {
		time.Sleep(delayAfterPress)
	}

	var releaseErr error
	for i := len(strokes) - 1; i >= 0; i-- {
		releaseErr = errors.Join(releaseErr, hid.KeyUp(strokes[i]))
	}
	if releaseErr != nil {
		// Best-effort second release pass prevents a transient failure from
		// leaving a modifier key logically held in the driver.
		for i := len(strokes) - 1; i >= 0; i-- {
			releaseErr = errors.Join(releaseErr, hid.KeyUp(strokes[i]))
		}
	}
	if delayAfterPress > 0 {
		time.Sleep(delayAfterPress)
	}
	if delayAfterRelease > 0 {
		time.Sleep(delayAfterRelease)
	} else {
		time.Sleep(time.Millisecond)
	}
	if releaseErr != nil {
		return fmt.Errorf("Interception key-up failed: %w", releaseErr)
	}
	return nil
}


func keyInput(vk uint16, down bool) keyboardInput {
	flags := uint32(0)
	if !down {
		flags = keyeventKeyup
	}
	return keyboardInput{VK: vk, Flags: flags}
}

func (p *windowsPlatform) SendKey(key string) error {
	p.outputMu.Lock()
	defer p.outputMu.Unlock()

	if p.interceptionActive {
		var (
			strokes []uint16
			err error
		)
		if runes := []rune(key); len(runes) == 1 {
			strokes, err = interceptionStrokesForForegroundRune(runes[0])
		} else {
			strokes, err = interceptionStrokesForKey(key)
		}
		if err != nil {
			return err
		}
		return sendInterceptionStrokes(strokes, 50*time.Millisecond, 50*time.Millisecond)
	}
	return p.sendInputKey(key)
}

func (p *windowsPlatform) sendInputKey(key string) error {
	name := strings.ToLower(key)
	vk, ok := map[string]uint16{
		"enter": vkReturn, "escape": vkEscape, "space": vkSpace,
		"tab": vkTab, "backspace": vkBack, "delete": vkDelete, "insert": vkInsert,
		"home": vkHome, "end": vkEnd, "pageup": vkPrior, "pagedown": vkNext,
		"left": vkLeft, "arrowleft": vkLeft, "right": vkRight, "arrowright": vkRight,
		"up": vkUp, "arrowup": vkUp, "down": vkDown, "arrowdown": vkDown,
		"capslock": vkCapital, "ctrl": vkControl, "shift": vkShift, "alt": vkMenu,
		"win": vkLWin, "numlock": 0x90, "scrolllock": 0x91,
		"printscreen": 0x2C, "pausebreak": 0x13,
		"numpadmultiply": 0x6A, "numpadadd": 0x6B,
		"numpadsubtract": 0x6D, "numpaddecimal": 0x6E, "numpaddivide": 0x6F,
	}[name]

	if !ok && strings.HasPrefix(name, "f") {
		if number, err := strconv.Atoi(strings.TrimPrefix(name, "f")); err == nil && number >= 1 && number <= 24 {
			if number <= 12 {
				vk = vkF1 + uint16(number-1)
			} else {
				vk = uint16(0x7C + number - 13)
			}
			ok = true
		}
	}
	if !ok && strings.HasPrefix(name, "numpad") {
		if number, err := strconv.Atoi(strings.TrimPrefix(name, "numpad")); err == nil && number >= 0 && number <= 9 {
			vk = vkNumpad0 + uint16(number)
			ok = true
		}
	}
	if !ok && len([]rune(key)) == 1 {
		runes := []rune(key)
		if runes[0] >= 'a' && runes[0] <= 'z' {
			vk = uint16(runes[0] - 'a' + 'A')
			ok = true
		} else if runes[0] >= 'A' && runes[0] <= 'Z' {
			vk = uint16(runes[0])
			ok = true
		} else if runes[0] >= '0' && runes[0] <= '9' {
			vk = uint16(runes[0])
			ok = true
		}
	}
	if !ok {
		return fmt.Errorf("unsupported key %q", key)
	}
	return sendKeyboardInputs([]keyboardInput{keyInput(vk, true), keyInput(vk, false)})
}

func sendKeyboardInputs(inputs []keyboardInput) error {
	if len(inputs) == 0 {
		return nil
	}

	native := make([]winInput, len(inputs))
	for i, input := range inputs {
		native[i].Type = 1 // INPUT_KEYBOARD
		binary.LittleEndian.PutUint16(native[i].Data[0:2], input.VK)
		binary.LittleEndian.PutUint16(native[i].Data[2:4], input.Scan)
		binary.LittleEndian.PutUint32(native[i].Data[4:8], input.Flags)
		binary.LittleEndian.PutUint32(native[i].Data[8:12], input.Time)
		binary.LittleEndian.PutUint64(native[i].Data[16:24], uint64(input.Extra))
	}

	sent, _, _ := procSendInput.Call(
		uintptr(len(native)),
		uintptr(unsafe.Pointer(&native[0])),
		unsafe.Sizeof(native[0]),
	)
	if int(sent) != len(native) {
		err := syscall.GetLastError()
		if err != nil {
			return fmt.Errorf("SendInput inserted %d of %d keyboard events: %w", sent, len(native), err)
		}
		return fmt.Errorf("SendInput inserted %d of %d keyboard events; input may be blocked by Windows integrity levels", sent, len(native))
	}
	return nil
}

func (p *windowsPlatform) Speak(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	config := p.service.configSnapshot()
	language := languageFromConfig(config)
	if err := p.ensureTTSEngine(language); err != nil {
		return fmt.Errorf("speech synthesis model unavailable: %w", err)
	}

	p.ttsMu.Lock()
	if p.ttsEngine == nil {
		p.ttsMu.Unlock()
		return fmt.Errorf("speech synthesis model is not loaded")
	}
	samples, sampleRate, err := p.ttsEngine.Generate(text)
	p.ttsMu.Unlock()
	if err != nil {
		return err
	}
	if len(samples) == 0 {
		return nil
	}

	root := filepath.Join(p.service.dataDir, "speech")
	tempFile, err := os.CreateTemp(root, "feedback-*.wav")
	if err != nil {
		return fmt.Errorf("create temporary TTS output: %w", err)
	}
	out := tempFile.Name()
	if err := tempFile.Close(); err != nil {
		_ = os.Remove(out)
		return err
	}
	defer os.Remove(out)

	if err := writeWAV(out, samples, sampleRate); err != nil {
		return fmt.Errorf("write generated speech audio: %w", err)
	}
	speech := nestedMap(nestedMap(config, "feedback"), "speech")
	return playWAV(out, numberValue(speech["volume"], 0.5))
}

func playWAV(path string, volume float64) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	rate, channels, pcm, err := parsePCM16WAV(data)
	if err != nil {
		return err
	}

	volume = max(0, min(1, volume))
	for i := 0; i+1 < len(pcm); i += 2 {
		sample := int16(binary.LittleEndian.Uint16(pcm[i : i+2]))
		scaled := int16(float64(sample) * volume)
		binary.LittleEndian.PutUint16(pcm[i:i+2], uint16(scaled))
	}

	stream, err := wasapi.OpenPlayback("", wasapi.Config{
		Rate: rate, Channels: channels, Format: wasapi.S16,
	})
	if err != nil {
		return err
	}
	defer stream.Close()

	if _, err := stream.Write(pcm); err != nil {
		return err
	}
	return stream.Drain()
}

func parsePCM16WAV(data []byte) (rate, channels int, pcm []byte, err error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return 0, 0, nil, fmt.Errorf("invalid RIFF/WAVE file")
	}

	var (
		audioFormat uint16
		bitsPerSample uint16
		haveFormat bool
	)
	for offset := 12; offset+8 <= len(data); {
		chunkName := string(data[offset : offset+4])
		chunkSize := uint64(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		start := offset + 8
		end := uint64(start) + chunkSize
		if end > uint64(len(data)) {
			return 0, 0, nil, fmt.Errorf("WAV chunk %q exceeds file bounds", chunkName)
		}

		switch chunkName {
		case "fmt ":
			if chunkSize < 16 {
				return 0, 0, nil, fmt.Errorf("invalid WAV fmt chunk")
			}
			audioFormat = binary.LittleEndian.Uint16(data[start : start+2])
			channels = int(binary.LittleEndian.Uint16(data[start+2 : start+4]))
			rate = int(binary.LittleEndian.Uint32(data[start+4 : start+8]))
			bitsPerSample = binary.LittleEndian.Uint16(data[start+14 : start+16])
			haveFormat = true
		case "data":
			pcm = append([]byte(nil), data[start:int(end)]...)
		}

		offset = int(end)
		if offset%2 != 0 {
			offset++
		}
	}
	if !haveFormat || len(pcm) == 0 {
		return 0, 0, nil, fmt.Errorf("WAV file is missing fmt or data chunk")
	}
	if audioFormat != 1 || bitsPerSample != 16 || channels < 1 || channels > 2 || rate < 8000 {
		return 0, 0, nil, fmt.Errorf(
			"unsupported TTS WAV format (format=%d, channels=%d, rate=%d, bits=%d); expected mono/stereo 16-bit PCM",
			audioFormat, channels, rate, bitsPerSample,
		)
	}
	if len(pcm)%(channels*2) != 0 {
		return 0, 0, nil, fmt.Errorf("WAV data is not aligned to complete PCM frames")
	}
	return rate, channels, pcm, nil
}

func (p *windowsPlatform) ActiveWindowName() string {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return ""
	}

	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != 0 {
		process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err == nil {
			defer windows.CloseHandle(process)
			buf := make([]uint16, 32768)
			size := uint32(len(buf))
			if windows.QueryFullProcessImageName(process, 0, &buf[0], &size) == nil {
				return filepath.Base(windows.UTF16ToString(buf[:size]))
			}
		}
	}

	length, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf)
}

func keyName(vk uint32, scanCode uint32) string {
	switch uint32(vk) {
	case vkControl, vkLControl, vkRControl:
		return "ctrl"
	case vkShift, vkLShift, vkRShift:
		return "shift"
	case vkMenu, vkLMenu, vkRMenu:
		return "alt"
	case vkLWin, vkRWin:
		return "win"
	case vkReturn:
		return "enter"
	case vkEscape:
		return "escape"
	case vkSpace:
		return "space"
	case vkBack:
		return "backspace"
	case vkTab:
		return "tab"
	case vkPrior:
		return "pageUp"
	case vkNext:
		return "pageDown"
	case vkHome:
		return "home"
	case vkEnd:
		return "end"
	case vkLeft:
		return "arrowLeft"
	case vkRight:
		return "arrowRight"
	case vkUp:
		return "arrowUp"
	case vkDown:
		return "arrowDown"
	case vkDelete:
		return "delete"
	case vkInsert:
		return "insert"
	case vkCapital:
		return "capsLock"
	case 0x90:
		return "numLock"
	case 0x91:
		return "scrollLock"
	case 0x2C:
		return "printScreen"
	case 0x13:
		return "pauseBreak"
	case 0xBC:
		return "comma"
	case 0xBD:
		return "minus"
	case 0xBE:
		return "period"
	case 0x6A:
		return "numpadMultiply"
	case 0x6B:
		return "numpadAdd"
	case 0x6D:
		return "numpadSubtract"
	case 0x6E:
		return "numpadDecimal"
	case 0x6F:
		return "numpadDivide"
	}

	if vk >= vkA && vk <= vkZ {
		return strings.ToLower(string(rune('A' + uint32(vk-vkA))))
	}
	if vk >= vk0 && vk <= vk9 {
		return string(rune('0' + uint32(vk-vk0)))
	}
	if vk >= vkNumpad0 && vk <= vkNumpad9 {
		return "numpad" + string(rune('0'+uint32(vk-vkNumpad0)))
	}
	if vk >= vkF1 && vk <= vkF12 {
		return fmt.Sprintf("f%d", uint32(vk-vkF1)+1)
	}
	if vk >= 0x7C && vk <= 0x87 {
		return fmt.Sprintf("f%d", uint32(vk-0x7C)+13)
	}

	// The original shortcut list includes the Hungarian accented letters.
	// Resolve OEM keys using the active foreground window's keyboard layout.
	if translated := translatedKeyName(vk, scanCode); translated != "" {
		return translated
	}
	return fmt.Sprintf("unknown[%d]", vk)
}

func translatedKeyName(vk uint32, scanCode uint32) string {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return ""
	}

	var pid uint32
	threadID, _, _ := procGetWindowThreadProcessId.Call(
		hwnd,
		uintptr(unsafe.Pointer(&pid)),
	)
	if threadID == 0 {
		return ""
	}

	layout, _, _ := procGetKeyboardLayout.Call(threadID)
	if layout == 0 {
		return ""
	}

	var keyState [256]byte
	if ok, _, _ := procGetKeyboardState.Call(uintptr(unsafe.Pointer(&keyState[0]))); ok == 0 {
		return ""
	}

	var output [8]uint16
	count, _, _ := procToUnicodeEx.Call(
		uintptr(vk),
		uintptr(scanCode),
		uintptr(unsafe.Pointer(&keyState[0])),
		uintptr(unsafe.Pointer(&output[0])),
		uintptr(len(output)),
		0,
		layout,
	)
	if int32(count) <= 0 || count > uintptr(len(output)) {
		return ""
	}

	value := strings.ToLower(windows.UTF16ToString(output[:count]))
	switch value {
	case "é", "ó", "ü", "ö", "ő", "ű", "ú", "á", "í":
		return value
	default:
		return ""
	}
}
