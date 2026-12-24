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
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/gen2brain/wasapi"
	"github.com/moutend/go-hook/pkg/keyboard"
	"github.com/moutend/go-hook/pkg/mouse"
	"github.com/moutend/go-hook/pkg/types"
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
	interceptionActive bool
	cancel            context.CancelFunc
	keys             chan types.KeyboardEvent
	mice             chan types.MouseEvent
	pressed          map[string]bool
	active           bool
	keyboardInstalled bool
	mouseInstalled    bool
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
	p.keys = make(chan types.KeyboardEvent, 4096)
	p.mice = make(chan types.MouseEvent, 1024)
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.mu.Unlock()

	if err := keyboard.Install(nil, p.keys); err != nil {
		p.mu.Lock()
		p.active = false
		cancel()
		p.mu.Unlock()
		return fmt.Errorf("install keyboard hook: %w", err)
	}
	p.mu.Lock()
	p.keyboardInstalled = true
	p.mu.Unlock()

	if err := mouse.Install(nil, p.mice); err != nil {
		_ = keyboard.Uninstall()
		p.mu.Lock()
		p.keyboardInstalled = false
		p.active = false
		cancel()
		p.mu.Unlock()
		return fmt.Errorf("install mouse hook: %w", err)
	}
	p.mu.Lock()
	p.mouseInstalled = true
	p.mu.Unlock()

	go p.inputLoop(ctx)

	if boolValue(nestedMap(p.service.configSnapshot(), "others")["useInterception"]) {
		if err := p.SetInterception(true); err != nil {
			p.service.log("Interception is enabled in settings, but could not be initialized. Falling back to SendInput: "+err.Error(), "Warning", false)
		} else {
			p.service.log("Interception keyboard backend initialized", "Info", false)
		}
	}
	return nil
}

func (p *windowsPlatform) Close() {
	p.mu.Lock()
	cancel := p.cancel
	keyboardInstalled := p.keyboardInstalled
	mouseInstalled := p.mouseInstalled
	p.active = false
	p.keyboardInstalled = false
	p.mouseInstalled = false
	p.cancel = nil
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	p.stopRecording(true)
	if keyboardInstalled {
		_ = keyboard.Uninstall()
	}
	if mouseInstalled {
		_ = mouse.Uninstall()
	}
	if err := p.SetInterception(false); err != nil {
		p.service.log("Interception shutdown failed: "+err.Error(), "Warning", false)
	}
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
	var candidates []string
	if configured := strings.TrimSpace(os.Getenv("VOICE_TO_TEXT_INTERCEPTION_DLL")); configured != "" {
		candidates = append(candidates, configured)
	}
	if executable, err := os.Executable(); err == nil {
		dir := filepath.Dir(executable)
		candidates = append(candidates,
			filepath.Join(dir, "interception.dll"),
			filepath.Join(dir, "libs", "interception.dll"),
			filepath.Join(dir, "build", "native", "interception.dll"),
		)
	}
	if workingDir, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(workingDir, "interception.dll"),
			filepath.Join(workingDir, "libs", "interception.dll"),
			filepath.Join(workingDir, "build", "native", "interception.dll"),
		)
	}
	candidates = append(candidates, filepath.Join(p.service.dataDir, "interception.dll"))

	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && info.Mode().IsRegular() {
			absolute, absErr := filepath.Abs(candidate)
			if absErr == nil {
				return absolute, nil
			}
			return candidate, nil
		}
	}
	return "", fmt.Errorf("interception.dll was not found. Run scripts/download-interception-runtime.ps1 or set VOICE_TO_TEXT_INTERCEPTION_DLL")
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
			case types.WM_KEYDOWN, types.WM_SYSKEYDOWN:
				p.handleInput(key, true, &wasMatched, &autoReleaseTimer)
			case types.WM_KEYUP, types.WM_SYSKEYUP:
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

	hold := boolValue(input["holdToActivate"])
	if hold {
		if edge {
			if !p.allowedWindow(config) {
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

func mouseKey(event types.MouseEvent) (string, bool, bool) {
	switch event.Message {
	case types.WM_LBUTTONDOWN:
		return "mouse1", true, true
	case types.WM_LBUTTONUP:
		return "mouse1", false, true
	case types.WM_RBUTTONDOWN:
		return "mouse2", true, true
	case types.WM_RBUTTONUP:
		return "mouse2", false, true
	case types.Message(0x0207): // WM_MBUTTONDOWN
		return "mouse3", true, true
	case types.Message(0x0208): // WM_MBUTTONUP
		return "mouse3", false, true
	case types.Message(0x020B): // WM_XBUTTONDOWN
		button := event.MouseData >> 16
		if button == 1 {
			return "mouse4", true, true
		}
		if button == 2 {
			return "mouse5", true, true
		}
	case types.Message(0x020C): // WM_XBUTTONUP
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
	go p.transcribe(audio, prefix)
}

func (p *windowsPlatform) transcribe(audio []float32, prefix string) {
	if len(audio) < 4000 {
		p.service.log("Recording too short", "Warning", true)
		return
	}

	root := filepath.Join(p.service.dataDir, "speech")
	modelDir := filepath.Join(root, "models")
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		p.service.log("Could not create speech model folder: "+err.Error(), "Error", false)
		return
	}

	bin := os.Getenv("VOICE_TO_TEXT_WHISPER_BIN")
	if bin == "" {
		bin = filepath.Join(root, "whisper-cli.exe")
	}

	config := p.service.configSnapshot()
	speechConfig := nestedMap(config, "speechRecognition")
	lang := strings.ToLower(stringValue(speechConfig["language"]))
	if lang == "" {
		lang = "hu-hu"
	}

	model := os.Getenv("VOICE_TO_TEXT_WHISPER_MODEL_HU")
	if strings.HasPrefix(lang, "en") {
		model = os.Getenv("VOICE_TO_TEXT_WHISPER_MODEL_EN")
	}
	if model == "" {
		name := "ggml-pusmogo-hu-q5_0.bin"
		if strings.HasPrefix(lang, "en") {
			name = "ggml-large-v3-turbo-q5_0.bin"
		}
		model = filepath.Join(modelDir, name)
	}

	if _, err := os.Stat(bin); err != nil {
		p.service.log("whisper-cli.exe missing: "+bin, "Error", false)
		return
	}
	if _, err := os.Stat(model); err != nil {
		p.service.log("Whisper model missing: "+model, "Error", false)
		return
	}

	wav := filepath.Join(root, "recording.wav")
	if err := writeWAV(wav, audio, 16000); err != nil {
		p.service.log("Could not prepare recording: "+err.Error(), "Error", false)
		return
	}
	defer os.Remove(wav)

	language := strings.SplitN(lang, "-", 2)[0]
	args := []string{"-m", model, "-f", wav, "-l", language, "-nt", "-np"}

	words, _ := speechConfig["customWordsAndPhrases"].([]any)
	var prompt []string
	for _, value := range words {
		word := strings.TrimSpace(fmt.Sprint(value))
		if word != "" {
			prompt = append(prompt, word)
		}
	}
	if len(prompt) > 0 {
		args = append(args, "--prompt", strings.Join(prompt, ", "))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		p.service.log("Whisper failed: "+err.Error()+" "+strings.TrimSpace(stderr.String()), "Error", false)
		return
	}

	transcript := strings.TrimSpace(stdout.String())
	transcript = strings.TrimSpace(strings.TrimPrefix(transcript, "[BLANK_AUDIO]"))
	if transcript != "" {
		p.service.processTranscript(transcript, prefix)
	}
}

func writeWAV(path string, samples []float32, rate int) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()

	dataSize := uint32(len(samples) * 2)
	header := make([]byte, 44)
	copy(header[0:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], 36+dataSize)
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1)
	binary.LittleEndian.PutUint16(header[22:24], 1)
	binary.LittleEndian.PutUint32(header[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(header[28:32], uint32(rate*2))
	binary.LittleEndian.PutUint16(header[32:34], 2)
	binary.LittleEndian.PutUint16(header[34:36], 16)
	copy(header[36:40], "data")
	binary.LittleEndian.PutUint32(header[40:44], dataSize)

	if _, err := file.Write(header); err != nil {
		return err
	}
	for _, sample := range samples {
		v := int16(max(-1, min(1, float64(sample))) * 32767)
		if err := binary.Write(file, binary.LittleEndian, v); err != nil {
			return err
		}
	}
	return nil
}

func (p *windowsPlatform) TypeText(text string, delay time.Duration) error {
	p.outputMu.Lock()
	defer p.outputMu.Unlock()

	if p.interceptionActive {
		for _, character := range text {
			strokes, err := interceptionStrokesForRune(character)
			if err != nil {
				return err
			}
			if err := sendInterceptionStrokes(strokes, delay, delay); err != nil {
				return err
			}
		}
		return nil
	}

	for _, r := range text {
		for _, unit := range utf16.Encode([]rune{r}) {
			inputs := []keyboardInput{
				{Scan: unit, Flags: keyeventUnicode},
				{Scan: unit, Flags: keyeventUnicode | keyeventKeyup},
			}
			if err := sendKeyboardInputs(inputs); err != nil {
				return err
			}
		}
		if delay > 0 {
			time.Sleep(delay)
		}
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
	for _, key := range strokes {
		releaseErr = errors.Join(releaseErr, hid.KeyUp(key))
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
		strokes, err := interceptionStrokesForKey(key)
		if err != nil {
			return err
		}
		// The original helper defaults both Interception delays to 50 ms.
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
	p.ttsMu.Lock()
	defer p.ttsMu.Unlock()

	config := p.service.configSnapshot()
	language := languageFromConfig(config)
	root := filepath.Join(p.service.dataDir, "speech")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}

	// The v1.13.8 CLI is used here because it supports Piper's bundled
	// espeak-ng-data directory. Sherpa-ONNX v2 removed that embedded frontend.
	bin := os.Getenv("VOICE_TO_TEXT_TTS_BIN")
	if bin == "" {
		bin = filepath.Join(root, "sherpa-onnx-offline-tts.exe")
	}

	voice := "hu_HU-berta-medium"
	modelEnv := "VOICE_TO_TEXT_TTS_MODEL_HU"
	tokensEnv := "VOICE_TO_TEXT_TTS_TOKENS_HU"
	dataEnv := "VOICE_TO_TEXT_TTS_DATA_HU"
	if language == "en" {
		voice = "en_US-libritts_r-medium"
		modelEnv = "VOICE_TO_TEXT_TTS_MODEL_EN"
		tokensEnv = "VOICE_TO_TEXT_TTS_TOKENS_EN"
		dataEnv = "VOICE_TO_TEXT_TTS_DATA_EN"
	}

	voiceDir := filepath.Join(root, "voices", voice)
	model := os.Getenv(modelEnv)
	if model == "" {
		model = filepath.Join(voiceDir, voice+".onnx")
	}
	tokens := os.Getenv(tokensEnv)
	if tokens == "" {
		tokens = filepath.Join(voiceDir, "tokens.txt")
	}
	dataDir := os.Getenv(dataEnv)
	if dataDir == "" {
		dataDir = filepath.Join(voiceDir, "espeak-ng-data")
	}

	if _, err := os.Stat(bin); err != nil {
		return fmt.Errorf("Sherpa-ONNX v1.13.8 offline TTS executable missing: %s", bin)
	}
	if _, err := os.Stat(model); err != nil {
		return fmt.Errorf("TTS voice model missing: %s", model)
	}
	if _, err := os.Stat(tokens); err != nil {
		return fmt.Errorf("TTS tokens file missing: %s", tokens)
	}
	for _, name := range []string{"phontab", "phonindex", "phondata", "intonations"} {
		if _, err := os.Stat(filepath.Join(dataDir, name)); err != nil {
			return fmt.Errorf("TTS espeak-ng data missing or incomplete (%s): %s", name, dataDir)
		}
	}

	tempFile, err := os.CreateTemp(root, "feedback-*.wav")
	if err != nil {
		return fmt.Errorf("create temporary TTS output: %w", err)
	}
	out := tempFile.Name()
	if err := tempFile.Close(); err != nil {
		_ = os.Remove(out)
		return err
	}
	if err := os.Remove(out); err != nil {
		return fmt.Errorf("prepare temporary TTS output: %w", err)
	}
	defer os.Remove(out)

	args := []string{
		"--vits-model=" + model,
		"--vits-tokens=" + tokens,
		"--vits-data-dir=" + dataDir,
		"--output-filename=" + out,
		"--sid=0",
		"--num-threads=" + strconv.Itoa(max(1, runtime.NumCPU()/2)),
		text,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Sherpa-ONNX TTS failed: %w: %s", err, strings.TrimSpace(stderr.String()))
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

func keyName(vk types.VKCode, scanCode uint32) string {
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

func translatedKeyName(vk types.VKCode, scanCode uint32) string {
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
