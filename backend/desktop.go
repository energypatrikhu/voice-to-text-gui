package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
)

//go:embed resources/translations/*.json
var translationFiles embed.FS

type KeyboardBackendStatus struct {
	InterceptionDriverInstalled bool   `json:"interceptionDriverInstalled"`
	InterceptionActive          bool   `json:"interceptionActive"`
	SelectedBackend             string `json:"selectedBackend"`
	ActiveBackend               string `json:"activeBackend"`
	Error                       string `json:"error,omitempty"`
}

type AvailableWindow struct {
	Title          string `json:"title"`
	Executable     string `json:"executable"`
	ExecutablePath string `json:"executablePath"`
}

type SpeechEngineStatus struct {
	RecognitionEngine  string `json:"recognitionEngine"`
	RecognitionBackend string `json:"recognitionBackend"`
	RecognitionReady   bool   `json:"recognitionReady"`
	SynthesisEngine   string `json:"synthesisEngine"`
	SynthesisEnabled  bool   `json:"synthesisEnabled"`
	SynthesisReady    bool   `json:"synthesisReady"`
	SynthesisVoice    string `json:"synthesisVoice"`
}

type platformRuntime interface {
	Start() error
	Close()
	Speak(text string) error
	TypeText(text string) error
	SendKey(key string) error
	ActiveWindowName() string
	KeyboardBackendStatus() KeyboardBackendStatus
	SpeechEngineStatus() SpeechEngineStatus
	SetKeyboardBackend(backend string) error
	SetShortcutRecording(enabled bool)
	ListAvailableWindows() ([]AvailableWindow, error)
	InstallKeyboardBackendDriver(backend string) error
	RefreshSpeechModels()
}

type Macro struct {
	Handler string "json:\"handler\""
	Prefix  string "json:\"prefix\""
	Text    string "json:\"text\""
}

type BootstrapData struct {
	Config                map[string]any        `json:"config"`
	Macros                []Macro               `json:"macros"`
	Translations          map[string]any        `json:"translations"`
	AppVersion            string                `json:"appVersion"`
	WailsVersion          string                `json:"wailsVersion"`
	StartupDate           string                `json:"startupDate"`
	Mode                  string                `json:"mode"`
	KeyboardBackendStatus KeyboardBackendStatus `json:"keyboardBackendStatus"`
}


type DesktopService struct {
	updateCheckMu sync.Mutex
	updateProvider *configurableGitHubProvider
	updaterEnabled bool
	updateScheduleChanged chan struct{}
	updateSchedulerStop chan struct{}
	updateSchedulerOnce sync.Once
	updateSchedulerStopOnce sync.Once
	pendingUpdateVersion string
	pendingUpdate        *updater.Release
	mu                      sync.RWMutex
	initializeMu            sync.Mutex

	app          *application.App
	platform     platformRuntime
	config       map[string]any
	macros       []Macro
	translations map[string]any
	dataDir       string
	legacyDataDirs []string
	migratedFrom  string
	startupDate   string
	initialized   bool
}

func NewDesktopService() *DesktopService {
	configDir, err := os.UserConfigDir()
	if err != nil || configDir == "" {
		configDir, _ = os.UserHomeDir()
	}
	dataDir := filepath.Join(configDir, "voice-to-text")
	_ = os.MkdirAll(dataDir, 0o755)

	s := &DesktopService{
		dataDir: dataDir,
		legacyDataDirs: []string{
			filepath.Join(configDir, "voice-to-text", "voice-to-text"),
			filepath.Join(configDir, "voice-to-text", "Voice To Text"),
			filepath.Join(configDir, "Voice To Text", "Voice To Text"),
			filepath.Join(configDir, "Voice To Text"),
		},
		startupDate: localeStartupDate(),
		config:      defaultConfig(),
		updateScheduleChanged: make(chan struct{}, 1),
		updateSchedulerStop: make(chan struct{}),
		macros:      defaultMacros(),
	}
	s.loadState()
	s.platform = newPlatformRuntime(s)
	return s
}

func (s *DesktopService) SetApplication(app *application.App, provider *configurableGitHubProvider, updaterEnabled bool) {
	s.mu.Lock()
	s.app = app
	s.updateProvider = provider
	s.updaterEnabled = updaterEnabled
	if provider != nil {
		provider.SetPrerelease(boolValue(nestedMap(s.config, "update")["allowPrerelease"]))
	}
	s.mu.Unlock()
}

func (s *DesktopService) CheckForUpdates() error {
	s.mu.RLock()
	updaterEnabled := s.updaterEnabled
	s.mu.RUnlock()
	if !updaterEnabled { return errors.New("updates are unavailable in development builds") }
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := s.checkForUpdate(ctx); err != nil { s.log("Update check failed: "+err.Error(), "Warning", false) }
	}()
	return nil
}

// checkForUpdate only queries GitHub. It never downloads, installs, or restarts.
func (s *DesktopService) checkForUpdate(ctx context.Context) error {
	if !s.updateCheckMu.TryLock() { return errors.New("another update operation is already in progress") }
	defer s.updateCheckMu.Unlock()
	s.mu.RLock()
	app := s.app
	updaterEnabled := s.updaterEnabled
	s.mu.RUnlock()
	if app == nil || !updaterEnabled { return errors.New("updater is not available") }
	s.mu.Lock()
	s.pendingUpdateVersion = ""
	s.pendingUpdate = nil
	s.mu.Unlock()
	s.emitUpdateStatus("checking", "", "")
	release, err := app.Updater.Check(ctx)
	if err != nil {
		s.emitUpdateStatus("error", "", err.Error())
		return fmt.Errorf("check GitHub Releases: %w", err)
	}
	if release == nil {
		s.emitUpdateStatus("up-to-date", "", "")
		s.log("The application is up to date.", "Info", false)
		return nil
	}
	s.mu.Lock()
	s.pendingUpdateVersion = release.Version
	s.pendingUpdate = release
	s.mu.Unlock()
	s.emitUpdateStatus("available", release.Version, "")
	s.log("Update "+release.Version+" is available.", "Info", false)
	return nil
}

// InstallUpdate starts installation only after an explicit frontend action.
func (s *DesktopService) InstallUpdate() error {
	s.mu.RLock()
	version := s.pendingUpdateVersion
	release := s.pendingUpdate
	provider := s.updateProvider
	app := s.app
	updaterEnabled := s.updaterEnabled
	s.mu.RUnlock()
	if !updaterEnabled || app == nil || provider == nil {
		return errors.New("updater is not available")
	}
	if version == "" || release == nil {
		return errors.New("there is no available update to install")
	}
	if !s.updateCheckMu.TryLock() {
		return errors.New("another update operation is already in progress")
	}

	go func() {
		defer s.updateCheckMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()

		s.emitUpdateStatus("downloading", version, "")
		s.log("Downloading update "+version+" to the Windows TEMP directory.", "Info", false)
		progress := func(written, total int64) {
			s.emitUpdateProgress(version, written, total)
		}
		if err := stageAndStartUpdateHelper(ctx, provider, release, progress); err != nil {
			s.emitUpdateStatus("error", version, err.Error())
			s.log("Update download or staging failed: "+err.Error(), "Warning", false)
			return
		}

		s.emitUpdateStatus("ready", version, "")
		s.log("Update "+version+" is ready; restarting the application.", "Info", false)
		app.Quit()
	}()
	return nil
}

func (s *DesktopService) emitUpdateStatus(state, version, message string) {
	s.emit("app:update-status", map[string]any{
		"state": state, "version": version, "error": message, "written": int64(0), "total": int64(0),
	})
}

func (s *DesktopService) emitUpdateProgress(version string, written, total int64) {
	s.emit("app:update-status", map[string]any{
		"state": "downloading", "version": version, "error": "",
		"written": written, "total": total,
	})
}

func (s *DesktopService) startUpdateScheduler() {
	s.mu.RLock()
	updaterEnabled := s.updaterEnabled
	s.mu.RUnlock()
	if !updaterEnabled {
		return
	}
	s.updateSchedulerOnce.Do(func() {
		go s.runUpdateScheduler()
	})
}

func (s *DesktopService) signalUpdateScheduleChanged() {
	select {
	case s.updateScheduleChanged <- struct{}{}:
	default:
	}
}

func (s *DesktopService) runUpdateScheduler() {
	for {
		update := nestedMap(s.configSnapshot(), "update")
		if !boolValue(update["autoCheck"]) {
			select {
			case <-s.updateScheduleChanged:
				continue
			case <-s.updateSchedulerStop:
				return
			}
		}

		intervalMinutes := numberValue(update["checkInterval"], 60)
		if intervalMinutes < 1 {
			intervalMinutes = 1
		}
		if intervalMinutes > 10080 {
			intervalMinutes = 10080
		}
		timer := time.NewTimer(time.Duration(intervalMinutes) * time.Minute)
		select {
		case <-timer.C:
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			if err := s.checkForUpdate(ctx); err != nil {
				s.log("Automatic update check failed: "+err.Error(), "Warning", false)
			}
			cancel()
		case <-s.updateScheduleChanged:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-s.updateSchedulerStop:
			timer.Stop()
			return
		}
	}
}

func (s *DesktopService) Close() {
	s.updateSchedulerStopOnce.Do(func() { close(s.updateSchedulerStop) })
	if s.platform != nil {
		s.platform.Close()
	}
}

func wailsFrameworkVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, dependency := range info.Deps {
		if dependency.Path == "github.com/wailsapp/wails/v3" {
			return dependency.Version
		}
	}
	return "unknown"
}

func localeStartupDate() string {
	loc, err := time.LoadLocation("Europe/Budapest")
	if err != nil {
		loc = time.Local
	}
	return time.Now().In(loc).Format("2006.01.02. 15-04-05")
}

func defaultConfig() map[string]any {
	return map[string]any{
		"logs": map[string]any{"debug": true, "saveToFile": true},
		"input": map[string]any{
			"holdToActivate": true,
			"delay": 30,
			"keyboardShortcuts": []any{
				map[string]any{"outputPrefix": nil, "shortcut": []any{"win", "h"}},
			},
			"autoRelease": map[string]any{"enabled": false, "releaseTime": 60},
		},
		"output": map[string]any{"textMode": "pasted", "typingDelay": 0},
		"feedback": map[string]any{
			"sounds": map[string]any{
				"enabled": true, "volume": 0.1, "mode": "default",
				"file": map[string]any{"filepath": nil, "basepath": nil, "basename": nil},
			},
			"speech": map[string]any{"enabled": true, "volume": 0.5},
			"language": "en",
		},
		"speechRecognition": map[string]any{
			"customWordsAndPhrases": []any{},
		},
		"replacers": map[string]any{"gameChatPrefixes": false, "gameChatPrefixMappings": defaultGameChatPrefixMappings()},
		"windowAllowList": map[string]any{"enabled": false, "windows": []any{}},
		"macros": map[string]any{"enabled": true},
		"commands": map[string]any{"enabled": true, "prefix": "!", "splitter": ":"},
		"update": map[string]any{
			"checkOnStartup": true, "allowPrerelease": false,
			"autoCheck": true, "checkInterval": 60,
		},
		"others": map[string]any{
			"mtaConsoleInputMode": false, "showActiveButtons": false,
			"keyboardBackend": "winapi",
		},
	}
}

func defaultMacros() []Macro {
	return []Macro{
		{
			Handler: "teszt",
			Prefix:  "",
			Text:    "Ez egy teszt makró, mely kiírja a 'szépnapot' makrót: {!makró:szépnapot}",
		},
		{Handler: "szépnapot", Prefix: "", Text: "Szép napot kívánok, hogy tetszik lenni?"},
	}
}

func (s *DesktopService) loadState() {
	s.importLegacyFile("config")
	s.importLegacyFile("macros")

	savedConfig := readJSON(filepath.Join(s.dataDir, "config.json"))
	if savedConfig != nil {
		savedOthers := nestedMap(savedConfig, "others")
		if _, hasKeyboardBackend := savedOthers["keyboardBackend"]; !hasKeyboardBackend {
			if boolValue(savedOthers["useInterception"]) {
				savedOthers["keyboardBackend"] = "interception"
			} else {
				savedOthers["keyboardBackend"] = "winapi"
			}
			savedConfig["others"] = savedOthers
		}
		s.config = mergeDefaults(defaultConfig(), savedConfig)
		delete(nestedMap(s.config, "replacers"), "punctuationMarks")
	}
	normalizeKeyboardTimingConfig(s.config)
	normalizeGameChatPrefixMappings(s.config)
	normalizeUpdateConfig(s.config)
	output := nestedMap(s.config, "output")
	output["textMode"] = normalizeTextInputMode(output["textMode"])
	s.config["output"] = output
	others := nestedMap(s.config, "others")
	others["keyboardBackend"] = normalizeKeyboardBackend(others["keyboardBackend"])
	delete(others, "useVirtualHID")
	delete(others, "useInterception")
	deleteRemovedOutputOptions(s.config)
	s.config["others"] = others
	speechRecognition := nestedMap(s.config, "speechRecognition")
	delete(speechRecognition, "language")
	s.config["speechRecognition"] = speechRecognition
	_ = writeJSON(filepath.Join(s.dataDir, "config.json"), s.config)

	if savedMacros := readJSONSlice(filepath.Join(s.dataDir, "macros.json")); savedMacros != nil {
		s.macros = savedMacros
	}
	_ = writeJSON(filepath.Join(s.dataDir, "macros.json"), s.macros)
	s.translations = loadTranslation(languageFromConfig(s.config))
}

func (s *DesktopService) importLegacyFile(name string) {
	target := filepath.Join(s.dataDir, name+".json")
	if _, err := os.Stat(target); err == nil {
		return
	}

	currentDir, _ := filepath.Abs(s.dataDir)
	for _, dir := range s.legacyDataDirs {
		legacyDir, _ := filepath.Abs(dir)
		if filepath.Clean(legacyDir) == filepath.Clean(currentDir) {
			continue
		}

		source := filepath.Join(dir, name+".json")
		data, err := os.ReadFile(source)
		if err != nil || len(data) == 0 {
			continue
		}

		var valid json.RawMessage
		if err := json.Unmarshal(data, &valid); err != nil {
			continue
		}

		if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
			continue
		}
		if err := os.WriteFile(target, data, 0o600); err != nil {
			continue
		}
		s.migratedFrom = dir
		return
	}
}

func readJSON(path string) map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var result map[string]any
	if json.Unmarshal(data, &result) != nil {
		return nil
	}
	return result
}

func readJSONSlice(path string) []Macro {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var result []Macro
	if json.Unmarshal(data, &result) != nil {
		return nil
	}
	return result
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func mergeDefaults(defaults, current map[string]any) map[string]any {
	result := make(map[string]any, len(defaults))
	for key, defaultValue := range defaults {
		currentValue, exists := current[key]
		if !exists {
			result[key] = defaultValue
			continue
		}
		defaultMap, defaultIsMap := defaultValue.(map[string]any)
		currentMap, currentIsMap := currentValue.(map[string]any)
		if defaultIsMap && currentIsMap {
			result[key] = mergeDefaults(defaultMap, currentMap)
		} else {
			result[key] = currentValue
		}
	}
	for key, value := range current {
		if _, exists := result[key]; !exists {
			result[key] = value
		}
	}
	return result
}

func loadTranslation(language string) map[string]any {
	path := "resources/translations/en.json"
	if language == "hu" {
		path = "resources/translations/hu.json"
	}
	data, err := translationFiles.ReadFile(path)
	if err != nil {
		return map[string]any{}
	}
	var result map[string]any
	if json.Unmarshal(data, &result) != nil {
		return map[string]any{}
	}
	return result
}

func languageFromConfig(config map[string]any) string {
	feedback := nestedMap(config, "feedback")
	if stringValue(feedback["language"]) == "hu" {
		return "hu"
	}
	return "en"
}

func nestedMap(value map[string]any, key string) map[string]any {
	result, _ := value[key].(map[string]any)
	if result == nil {
		return map[string]any{}
	}
	return result
}

func stringValue(value any) string {
	result, _ := value.(string)
	return result
}

func normalizeKeyboardBackend(value any) string {
	switch stringValue(value) {
	case "interception", "winapi":
		return stringValue(value)
	default:
		return "winapi"
	}
}

func normalizeTextInputMode(value any) string {
	switch stringValue(value) {
	case "typed":
		return "typed"
	case "pasted":
		return "pasted"
	default:
		return "pasted"
	}
}

func keyboardBackendActive(status KeyboardBackendStatus, backend string) bool {
	return backend != "interception" || status.InterceptionActive
}

func keyboardBackendLabel(backend string) string {
	if backend == "interception" {
		return "Interception"
	}
	return "Windows API"
}

func windowAllowListEntryMatches(entry, activeName, activePath string) bool {
	entry = strings.TrimSpace(entry)
	if entry == "" {
		return false
	}
	if strings.ContainsAny(entry, `/\\`) {
		return activePath != "" && strings.EqualFold(filepath.Clean(entry), filepath.Clean(activePath))
	}
	return strings.EqualFold(filepath.Base(entry), filepath.Base(activeName))
}

func (s *DesktopService) translation(fallback string, path ...string) string {
	s.mu.RLock()
	var value any = s.translations
	for _, key := range path {
		m, ok := value.(map[string]any)
		if !ok {
			s.mu.RUnlock()
			return fallback
		}
		value = m[key]
	}
	s.mu.RUnlock()

	if result, ok := value.(string); ok && result != "" {
		return result
	}
	return fallback
}

func interpolate(text string, values ...string) string {
	for i, value := range values {
		text = strings.ReplaceAll(text, fmt.Sprintf("{%d}", i), value)
	}
	return text
}

func boolValue(value any) bool {
	result, _ := value.(bool)
	return result
}

const maximumKeyboardDelayMS = 2000

// Keyboard delays are stored in milliseconds and clamped so malformed config
// values cannot stall the output worker for an unbounded amount of time.
func normalizeDelayMS(value any, fallback float64) float64 {
	delay := numberValue(value, fallback)
	if delay < 0 {
		return 0
	}
	if delay > maximumKeyboardDelayMS {
		return maximumKeyboardDelayMS
	}
	return delay
}

func normalizeUpdateConfig(config map[string]any) {
	update := nestedMap(config, "update")
	interval := numberValue(update["checkInterval"], 60)
	if interval < 1 {
		interval = 1
	}
	if interval > 10080 {
		interval = 10080
	}
	update["checkInterval"] = int(interval)
	config["update"] = update
}

func normalizeKeyboardTimingConfig(config map[string]any) {
	input := nestedMap(config, "input")
	input["delay"] = normalizeDelayMS(input["delay"], 30)
	config["input"] = input

	output := nestedMap(config, "output")
	output["typingDelay"] = normalizeDelayMS(output["typingDelay"], 0)
	config["output"] = output
}

func keyboardOutputDelays(config map[string]any) (inputDelay, typingDelay time.Duration) {
	input := nestedMap(config, "input")
	output := nestedMap(config, "output")
	inputDelay = time.Duration(normalizeDelayMS(input["delay"], 30) * float64(time.Millisecond))
	typingDelay = time.Duration(normalizeDelayMS(output["typingDelay"], 0) * float64(time.Millisecond))
	return inputDelay, typingDelay
}

func numberValue(value any, fallback float64) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	default:
		return fallback
	}
}

func asMap(value any) map[string]any {
	result, _ := value.(map[string]any)
	if result == nil {
		return map[string]any{}
	}
	return result
}

func jsonClone[T any](value T) T {
	data, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var result T
	if json.Unmarshal(data, &result) != nil {
		return value
	}
	return result
}

func (s *DesktopService) configSnapshot() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return jsonClone(s.config)
}

func (s *DesktopService) macrosSnapshot() []Macro {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Macro(nil), s.macros...)
}

func (s *DesktopService) emit(name string, data any) {
	s.mu.RLock()
	app := s.app
	s.mu.RUnlock()
	if app != nil {
		app.Event.Emit(name, data)
	}
}

func (s *DesktopService) log(message string, severity string, debug bool) {
	config := s.configSnapshot()
	logs := nestedMap(config, "logs")
	if debug && !boolValue(logs["debug"]) {
		return
	}
	now := time.Now()
	entryType := "Normal"
	if debug {
		entryType = "Debug"
	}
	s.emit("app:log", map[string]any{
		"type":      entryType,
		"severity":  severity,
		"lang":      "txt",
		"timestamp": now.UnixMilli(),
		"dateTime":  now.Format(time.RFC3339),
		"textArray": []any{message},
	})
}

func (s *DesktopService) Initialize() (BootstrapData, error) {
	s.initializeMu.Lock()
	defer s.initializeMu.Unlock()


	s.mu.RLock()
	alreadyInitialized := s.initialized
	migratedFrom := s.migratedFrom
	s.mu.RUnlock()

	if !alreadyInitialized {
		// Start waits for the configured offline speech engines to be
		// provisioned, initialized, and warmed up. The frontend keeps the
		// startup console visible until this call returns successfully.
		if err := s.platform.Start(); err != nil {
			s.log("Application is not ready: "+err.Error(), "Error", false)
			return BootstrapData{}, err
		}
		s.mu.Lock()
		s.initialized = true
		s.mu.Unlock()

		if migratedFrom != "" {
			s.log("Imported existing settings and macros from the previous user-data folder.", "Info", false)
		}
		s.log("Wails 3 desktop backend ready", "Info", false)

		config := s.configSnapshot()
		update := nestedMap(config, "update")
		s.mu.RLock()
		updaterEnabled := s.updaterEnabled
		s.mu.RUnlock()
		if updaterEnabled && boolValue(update["checkOnStartup"]) {
			if err := s.CheckForUpdates(); err != nil {
				s.log("Startup update check failed: "+err.Error(), "Warning", false)
			}
		}
		s.startUpdateScheduler()
	}

	s.mu.RLock()
	data := BootstrapData{
		Config:       jsonClone(s.config),
		Macros:       append([]Macro(nil), s.macros...),
		Translations: jsonClone(s.translations),
		AppVersion:  appVersion,
		WailsVersion: wailsFrameworkVersion(),
		StartupDate:  s.startupDate,
		Mode:         "production",
	}
	s.mu.RUnlock()
	data.KeyboardBackendStatus = s.keyboardBackendStatus()
	return data, nil
}

func (s *DesktopService) SaveConfig(value map[string]any) error {
	return s.updateConfig(value)
}

func (s *DesktopService) keyboardBackendStatus() KeyboardBackendStatus {
	status := s.platform.KeyboardBackendStatus()
	s.mu.RLock()
	status.SelectedBackend = normalizeKeyboardBackend(nestedMap(s.config, "others")["keyboardBackend"])
	s.mu.RUnlock()
	return status
}

func (s *DesktopService) GetKeyboardBackendStatus() KeyboardBackendStatus {
	return s.keyboardBackendStatus()
}

func (s *DesktopService) GetSpeechEngineStatus() SpeechEngineStatus {
	return s.platform.SpeechEngineStatus()
}

func (s *DesktopService) emitSpeechEngineStatus() {
	s.emit("speech-engines:updated", s.GetSpeechEngineStatus())
}

// SelectKeyboardBackend activates a backend before saving it. A backend that
// cannot be initialized is never written into the user's configuration.
func (s *DesktopService) SelectKeyboardBackend(backend string) (KeyboardBackendStatus, error) {
	if backend != "winapi" && backend != "interception" {
		return s.keyboardBackendStatus(), fmt.Errorf("unknown keyboard backend %q", backend)
	}

	s.mu.RLock()
	oldBackend := normalizeKeyboardBackend(nestedMap(s.config, "others")["keyboardBackend"])
	s.mu.RUnlock()

	if err := s.platform.SetKeyboardBackend(backend); err != nil {
		status := s.keyboardBackendStatus()
		s.emit("keyboard-backends:updated", status)
		return status, err
	}

	s.mu.Lock()
	others := nestedMap(s.config, "others")
	others["keyboardBackend"] = backend
	s.config["others"] = others
	updated := jsonClone(s.config)
	s.mu.Unlock()

	if err := writeJSON(filepath.Join(s.dataDir, "config.json"), updated); err != nil {
		_ = s.platform.SetKeyboardBackend(oldBackend)
		s.mu.Lock()
		others = nestedMap(s.config, "others")
		others["keyboardBackend"] = oldBackend
		s.config["others"] = others
		updated = jsonClone(s.config)
		s.mu.Unlock()
		status := s.keyboardBackendStatus()
		s.emit("config:updated", updated)
		s.emit("keyboard-backends:updated", status)
		return status, fmt.Errorf("save keyboard backend selection: %w", err)
	}

	s.log(fmt.Sprintf("%s keyboard backend enabled", keyboardBackendLabel(backend)), "Info", false)
	s.emit("config:updated", updated)
	status := s.keyboardBackendStatus()
	s.emit("keyboard-backends:updated", status)
	return status, nil
}

func (s *DesktopService) InstallKeyboardBackendDriver(backend string) (KeyboardBackendStatus, error) {
	if backend != "interception" {
		return s.keyboardBackendStatus(), fmt.Errorf("unknown keyboard backend %q", backend)
	}
	if err := s.platform.InstallKeyboardBackendDriver(backend); err != nil {
		status := s.keyboardBackendStatus()
		s.emit("keyboard-backends:updated", status)
		return status, err
	}
	status := s.keyboardBackendStatus()
	s.emit("keyboard-backends:updated", status)
	return status, nil
}

func (s *DesktopService) SetShortcutRecording(enabled bool) {
	s.platform.SetShortcutRecording(enabled)
}

func (s *DesktopService) ListAvailableWindows() ([]AvailableWindow, error) {
	return s.platform.ListAvailableWindows()
}

func (s *DesktopService) SaveMacros(value []Macro) error {
	return s.updateMacros(value)
}

func (s *DesktopService) AppendLog(value map[string]any) error {
	return s.appendLog(value)
}

func (s *DesktopService) SubmitText(input string) error {
	s.handleTextInput(input)
	return nil
}

func (s *DesktopService) updateConfig(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var next map[string]any
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}

	s.mu.Lock()
	oldLanguage := languageFromConfig(s.config)
	oldSpeechEnabled := boolValue(nestedMap(nestedMap(s.config, "feedback"), "speech")["enabled"])
	oldKeyboardBackend := normalizeKeyboardBackend(nestedMap(s.config, "others")["keyboardBackend"])
	oldUpdate := nestedMap(s.config, "update")
	oldAllowPrerelease := boolValue(oldUpdate["allowPrerelease"])
	oldAutoCheck := boolValue(oldUpdate["autoCheck"])
	oldCheckInterval := numberValue(oldUpdate["checkInterval"], 60)
	s.config = mergeDefaults(defaultConfig(), next)
	delete(nestedMap(s.config, "replacers"), "punctuationMarks")
	speechRecognition := nestedMap(s.config, "speechRecognition")
	delete(speechRecognition, "language")
	s.config["speechRecognition"] = speechRecognition
	normalizeKeyboardTimingConfig(s.config)
	normalizeGameChatPrefixMappings(s.config)
	normalizeUpdateConfig(s.config)
	output := nestedMap(s.config, "output")
	output["textMode"] = normalizeTextInputMode(output["textMode"])
	s.config["output"] = output
	newLanguage := languageFromConfig(s.config)
	newSpeechEnabled := boolValue(nestedMap(nestedMap(s.config, "feedback"), "speech")["enabled"])
	others := nestedMap(s.config, "others")
	newKeyboardBackend := normalizeKeyboardBackend(others["keyboardBackend"])
	others["keyboardBackend"] = newKeyboardBackend
	delete(others, "useVirtualHID")
	delete(others, "useInterception")
	deleteRemovedOutputOptions(s.config)
	s.config["others"] = others
	s.translations = loadTranslation(newLanguage)
	config := jsonClone(s.config)
	translations := jsonClone(s.translations)
	newUpdate := nestedMap(s.config, "update")
	newAllowPrerelease := boolValue(newUpdate["allowPrerelease"])
	newAutoCheck := boolValue(newUpdate["autoCheck"])
	newCheckInterval := numberValue(newUpdate["checkInterval"], 60)
	provider := s.updateProvider
	s.mu.Unlock()

	if provider != nil && oldAllowPrerelease != newAllowPrerelease {
		provider.SetPrerelease(newAllowPrerelease)
	}
	if oldAutoCheck != newAutoCheck || oldCheckInterval != newCheckInterval {
		s.signalUpdateScheduleChanged()
	}

	if oldKeyboardBackend != newKeyboardBackend || !keyboardBackendActive(s.platform.KeyboardBackendStatus(), newKeyboardBackend) {
		if err := s.platform.SetKeyboardBackend(newKeyboardBackend); err != nil {
			s.log(fmt.Sprintf("%s keyboard backend could not be activated: %s", keyboardBackendLabel(newKeyboardBackend), err), "Error", false)
			s.mu.Lock()
			others = nestedMap(s.config, "others")
			others["keyboardBackend"] = oldKeyboardBackend
			s.config["others"] = others
			config = jsonClone(s.config)
			s.mu.Unlock()
			s.emit("config:updated", config)
		} else {
			s.log(fmt.Sprintf("%s keyboard backend enabled", keyboardBackendLabel(newKeyboardBackend)), "Info", false)
		}
		s.emit("keyboard-backends:updated", s.keyboardBackendStatus())
	}

	if err := writeJSON(filepath.Join(s.dataDir, "config.json"), config); err != nil {
		s.log("Could not save settings: "+err.Error(), "Error", false)
	}
	if oldLanguage != newLanguage {
		s.emit("translations:updated", translations)
	}
	if oldLanguage != newLanguage || oldSpeechEnabled != newSpeechEnabled {
		s.platform.RefreshSpeechModels()
	}
	return nil
}

func (s *DesktopService) updateMacros(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var next []Macro
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	s.mu.Lock()
	s.macros = next
	macros := append([]Macro(nil), s.macros...)
	s.mu.Unlock()
	if err := writeJSON(filepath.Join(s.dataDir, "macros.json"), macros); err != nil {
		s.log("Could not save macros: "+err.Error(), "Error", false)
		return err
	}
	return nil
}

func (s *DesktopService) appendLog(value any) error {
	config := s.configSnapshot()
	if !boolValue(nestedMap(config, "logs")["saveToFile"]) {
		return nil
	}

	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var entry map[string]any
	if err := json.Unmarshal(data, &entry); err != nil {
		return err
	}
	filename := filepath.Base(stringValue(entry["filename"]))
	if filename == "." || filename == string(filepath.Separator) || filename == "" {
		filename = s.startupDate + ".log"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	logDir := filepath.Join(home, "Documents", "Voice To Text Logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return err
	}

	texts, _ := entry["textArray"].([]any)
	var parts []string
	for _, item := range texts {
		parts = append(parts, fmt.Sprint(item))
	}
	line := fmt.Sprintf("[%v] [%v] [%v] %s\n",
		entry["type"], entry["timestamp"], entry["severity"], strings.Join(parts, " "))
	return appendFile(filepath.Join(logDir, filename), line)
}

func appendFile(path, line string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.WriteString(line)
	return err
}

func (s *DesktopService) SelectAudioFile() error {
	s.mu.RLock()
	app := s.app
	s.mu.RUnlock()
	if app == nil {
		return errors.New("application is not ready")
	}
	path, err := app.Dialog.OpenFile().
		CanChooseFiles(true).
		AddFilter("Audio files", "*.mp3;*.wav;*.ogg;*.m4a").
		PromptForSingleSelection()
	if err != nil {
		return err
	}
	if path == "" {
		return nil
	}
	s.emit("audio:selected", map[string]any{
		"filepath": path,
		"basepath": len(filepath.Dir(path)) + 1,
		"basename": filepath.Base(path),
	})
	return nil
}

func (s *DesktopService) ServeCustomAudio(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	requested := r.URL.Query().Get("path")
	if requested == "" {
		http.Error(w, "missing audio path", http.StatusBadRequest)
		return
	}

	config := s.configSnapshot()
	sounds := nestedMap(nestedMap(config, "feedback"), "sounds")
	file := nestedMap(sounds, "file")
	configured := stringValue(file["filepath"])
	if configured == "" || filepath.Clean(requested) != filepath.Clean(configured) {
		http.NotFound(w, r)
		return
	}

	switch strings.ToLower(filepath.Ext(configured)) {
	case ".mp3", ".m4a", ".ogg", ".opus", ".flac", ".aac", ".wav", ".wma":
	default:
		http.Error(w, "unsupported audio file type", http.StatusUnsupportedMediaType)
		return
	}

	opened, err := os.Open(configured)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer opened.Close()

	info, err := opened.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 100*1024*1024 {
		http.Error(w, "invalid audio file", http.StatusBadRequest)
		return
	}

	if contentType := mime.TypeByExtension(strings.ToLower(filepath.Ext(configured))); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, filepath.Base(configured), info.ModTime(), opened)
}

func (s *DesktopService) playActivationSound() {
	config := s.configSnapshot()
	sounds := nestedMap(nestedMap(config, "feedback"), "sounds")
	if !boolValue(sounds["enabled"]) {
		return
	}

	volume := numberValue(sounds["volume"], 0.1)
	src := "/audio/activation-deactivation.mp3"
	if stringValue(sounds["mode"]) == "custom" {
		file := nestedMap(sounds, "file")
		src = stringValue(file["filepath"])
		if src == "" {
			return
		}
	}
	s.emit("audio:play", map[string]any{"src": src, "volume": volume})
}

func (s *DesktopService) PlayTest() error {
	config := s.configSnapshot()
	feedback := nestedMap(config, "feedback")
	sounds := nestedMap(feedback, "sounds")
	file := nestedMap(sounds, "file")
	volume := numberValue(sounds["volume"], 0.1)
	src := "/audio/activation-deactivation.mp3"
	if stringValue(sounds["mode"]) == "custom" {
		src = stringValue(file["filepath"])
		if src == "" {
			return nil
		}
	}
	s.emit("audio:play", map[string]any{"src": src, "volume": volume})
	return nil
}
func (s *DesktopService) handleTextInput(input string) {
	input = strings.TrimSpace(input)
	if input == "" {
		return
	}
	config := s.configSnapshot()
	commands := nestedMap(config, "commands")
	prefix := stringValue(commands["prefix"])
	if prefix == "" {
		prefix = "!"
	}
	if !strings.HasPrefix(input, prefix) {
		input = prefix + input
	}
	s.executeCommand(input, false)
}

func prepareTranscriptOutput(transcript, outputPrefix string, config map[string]any) (string, bool) {
	if outputPrefix != "" {
		transcript = strings.TrimSpace(outputPrefix + " " + transcript)
	}

	// Resolve app commands before MTA chat-prefix rewriting. In particular,
	// ordinary MTA speech gets a "say " prefix, but that prefix must never
	// become part of a macro name supplied through an output shortcut.
	commands := nestedMap(config, "commands")
	prefix := stringValue(commands["prefix"])
	if prefix == "" {
		prefix = "!"
	}
	if boolValue(commands["enabled"]) && strings.HasPrefix(transcript, prefix) {
		return transcript, true
	}

	others := nestedMap(config, "others")
	mtaMode := boolValue(others["mtaConsoleInputMode"])
	replacers := nestedMap(config, "replacers")
	if boolValue(replacers["gameChatPrefixes"]) {
		transcript = replaceGameChatPrefixWithMappings(transcript, mtaMode, replacers["gameChatPrefixMappings"])
	} else if mtaMode {
		// Console mode must still turn ordinary speech into an MTA "say"
		// command even when optional game-chat phrase replacement is disabled.
		transcript = replaceGameChatPrefixWithMappings(transcript, true, []any{})
	}
	return formatTranscriptForMTA(transcript, mtaMode), false
}

func (s *DesktopService) processTranscript(transcript, outputPrefix string) {
	transcript = strings.TrimSpace(transcript)
	if transcript == "" {
		return
	}
	s.log(fmt.Sprintf("Recognized speech: %q", transcript), "Info", false)
	transcript, isCommand := prepareTranscriptOutput(transcript, outputPrefix, s.configSnapshot())
	if isCommand {
		s.executeCommand(transcript, true)
		return
	}

	s.log("Output: "+transcript, "Info", false)
	if err := s.typeOutput(transcript, false); err != nil {
		s.log("Text injection failed: "+err.Error(), "Error", false)
	}
}
func formatTranscriptForMTA(text string, mtaMode bool) string {
	if mtaMode && !strings.HasPrefix(text, "/") {
		text = regexp.MustCompile(`(.*?)(,) `).ReplaceAllString(text, "$1 ")
	}
	return text
}


func defaultGameChatPrefixMappings() []any {
	return []any{
		map[string]any{"prefix": "/r", "phrases": []any{"rádió chat", "voki toki", "rádió"}},
		map[string]any{"prefix": "/b", "phrases": []any{"ócsai chat", "oké chat", "külső chat", "bécset", "pécsett"}},
		map[string]any{"prefix": "/s", "phrases": []any{"kiabáló chat", "ordító chat", "kiáltás chat", "felszólító chat"}},
		map[string]any{"prefix": "/me", "phrases": []any{"tevékenység", "cselekedet", "tett", "cselekvés", "me"}},
		map[string]any{"prefix": "/do", "phrases": []any{"történés", "eset", "esemény", "do"}},
		map[string]any{"prefix": "/szint", "phrases": []any{"szint"}},
		map[string]any{"prefix": "/handsup", "phrases": []any{"kezek fel"}},
		map[string]any{"prefix": "/fallfront", "phrases": []any{"hasra", "hasalás"}},
		map[string]any{"prefix": "/fall", "phrases": []any{"fekvés"}},
	}
}

func normalizeGameChatPrefixMappings(config map[string]any) {
	replacers := nestedMap(config, "replacers")
	raw, exists := replacers["gameChatPrefixMappings"]
	if !exists || raw == nil { raw = defaultGameChatPrefixMappings() }
	mappings, ok := raw.([]any)
	if !ok { mappings = defaultGameChatPrefixMappings() }
	normalized := make([]any, 0, len(mappings))
	for _, rawMapping := range mappings {
		mapping, ok := rawMapping.(map[string]any)
		if !ok { continue }
		prefix := strings.TrimSpace(stringValue(mapping["prefix"]))
		rawPhrases, ok := mapping["phrases"].([]any)
		if !ok { continue }
		phrases := make([]any, 0, len(rawPhrases))
		for _, rawPhrase := range rawPhrases {
			phrase, ok := rawPhrase.(string)
			if !ok { continue }
			phrase = strings.TrimSpace(phrase)
			if phrase != "" { phrases = append(phrases, phrase) }
		}
		normalized = append(normalized, map[string]any{"prefix": prefix, "phrases": phrases})
	}
	replacers["gameChatPrefixMappings"] = normalized
	config["replacers"] = replacers
}

func replaceGameChatPrefix(text string, mtaMode bool) string {
	return replaceGameChatPrefixWithMappings(text, mtaMode, defaultGameChatPrefixMappings())
}

func replaceGameChatPrefixWithMappings(text string, mtaMode bool, rawMappings any) string {
	type phraseMatch struct { prefix, phrase string }
	matches := make([]phraseMatch, 0)
	mappings, _ := rawMappings.([]any)
	for _, rawMapping := range mappings {
		mapping, ok := rawMapping.(map[string]any)
		if !ok { continue }
		prefix := strings.TrimSpace(stringValue(mapping["prefix"]))
		phrases, _ := mapping["phrases"].([]any)
		if prefix == "" { continue }
		for _, rawPhrase := range phrases {
			phrase, ok := rawPhrase.(string)
			if !ok { continue }
			phrase = strings.TrimSpace(phrase)
			if phrase != "" { matches = append(matches, phraseMatch{prefix: prefix, phrase: phrase}) }
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return len(matches[i].phrase) > len(matches[j].phrase) })
	lower := strings.ToLower(text)
	for _, item := range matches {
		if strings.HasPrefix(lower, strings.ToLower(item.phrase)+" ") {
			prefix := item.prefix
			if mtaMode { prefix = strings.TrimPrefix(prefix, "/") }
			return prefix + text[len(item.phrase):]
		}
	}
	if mtaMode {
		if strings.HasPrefix(text, "/") { return strings.TrimPrefix(text, "/") }
		return "say " + text
	}
	return text
}

func macroOutputText(macro Macro, mtaMode bool) string {
	text := macro.Text
	if macro.Prefix == "" {
		return text
	}

	prefix := macro.Prefix
	if mtaMode {
		prefix = strings.TrimPrefix(prefix, "/")
	}
	return strings.TrimSpace(prefix + " " + text)
}

func (s *DesktopService) executeCommand(command string, fromSpeech bool) {
	config := s.configSnapshot()
	options := nestedMap(config, "commands")
	if !boolValue(options["enabled"]) {
		return
	}

	prefix := stringValue(options["prefix"])
	splitter := stringValue(options["splitter"])
	if prefix == "" {
		prefix = "!"
	}
	if splitter == "" {
		splitter = ":"
	}

	body := strings.TrimPrefix(command, prefix)
	parts := strings.SplitN(body, splitter, 2)
	handler := strings.ToLower(strings.TrimSpace(parts[0]))
	argument := ""
	if len(parts) == 2 {
		argument = strings.TrimSpace(parts[1])
	}

	switch handler {
	case "makró", "makrók", "szöveg", "szövegek", "macro", "macros", "text", "texts":
		if !boolValue(nestedMap(config, "macros")["enabled"]) || argument == "" {
			s.log("Macro command received without an enabled macro handler: "+argument, "Warning", false)
			s.speakFeedback(s.translation("Unknown macro!", "speechFeedback", "commandHandler", "unknownMacro"))
			return
		}

		s.log("Macro requested: "+argument, "Info", false)
		macro, found := findMacro(s.macrosSnapshot(), argument)
		if !found {
			s.log("Unknown macro: "+argument, "Warning", false)
			s.speakFeedback(s.translation("Unknown macro!", "speechFeedback", "commandHandler", "unknownMacro"))
			return
		}

		text := macroOutputText(
			Macro{Handler: macro.Handler, Prefix: macro.Prefix, Text: s.expandInlineMacros(macro.Text, 0)},
			boolValue(nestedMap(config, "others")["mtaConsoleInputMode"]),
		)

		s.log("Macro triggered: "+macro.Handler, "Info", false)
		s.log("Macro output: "+text, "Info", false)
		if err := s.typeMacroText(text); err != nil {
			s.log("Macro output failed: "+err.Error(), "Error", false)
		}
		return
	}

	switch handler {
	case "activewindow", "aktívablak":
		name := s.platform.ActiveWindowName()
		text := interpolate(
			s.translation("Active window: {0}", "textFeedback", "commands", "activeWindow", "activeWindow"),
			name,
		)
		speech := interpolate(
			s.translation("Active window: {0}", "speechFeedback", "commands", "activeWindow", "activeWindow"),
			name,
		)
		s.log(text, "Info", false)
		s.speakFeedback(speech)

	case "exit", "kilépés", "bezárás", "close":
		s.speakFeedback(s.translation("Closing application...", "speechFeedback", "commands", "exit", "closingApp"))
		s.mu.RLock()
		app := s.app
		s.mu.RUnlock()
		if app != nil {
			app.Quit()
		}

	case "mtamód", "mtamode":
		s.mu.Lock()
		others := nestedMap(s.config, "others")
		enabled := !boolValue(others["mtaConsoleInputMode"])
		others["mtaConsoleInputMode"] = enabled
		s.config["others"] = others
		updated := jsonClone(s.config)
		s.mu.Unlock()

		if err := writeJSON(filepath.Join(s.dataDir, "config.json"), updated); err != nil {
			s.log("Could not save MTA mode setting: "+err.Error(), "Error", false)
		}
		s.emit("config:updated", updated)

		state := "disabled"
		if enabled {
			state = "enabled"
		}
		text := s.translation("MTA Console Input Mode: "+state, "textFeedback", "commands", "mtaMode", "mtaConsoleInputMode", state)
		speech := s.translation("MTA Console Input Mode: "+state, "speechFeedback", "commands", "mtaMode", "mtaConsoleInputMode", state)
		s.log(text, "Info", false)
		s.speakFeedback(speech)

	case "aktívgombok", "activebuttons":
		s.mu.Lock()
		others := nestedMap(s.config, "others")
		enabled := !boolValue(others["showActiveButtons"])
		others["showActiveButtons"] = enabled
		s.config["others"] = others
		updated := jsonClone(s.config)
		s.mu.Unlock()

		if err := writeJSON(filepath.Join(s.dataDir, "config.json"), updated); err != nil {
			s.log("Could not save active-button setting: "+err.Error(), "Error", false)
		}
		s.emit("config:updated", updated)

		state := "disabled"
		if enabled {
			state = "enabled"
		}
		text := s.translation("Show active buttons: "+state, "textFeedback", "commands", "showActiveButtons", "showActiveButtons", state)
		speech := s.translation("Show active buttons: "+state, "speechFeedback", "commands", "showActiveButtons", "showActiveButtons", state)
		s.log(text, "Info", false)
		s.speakFeedback(speech)

	case "mtabezárás", "mtakilépés", "closemta", "exitmta":
		active := strings.ToLower(s.platform.ActiveWindowName())
		if active != "gta_sa.exe" && active != "proxy_sa.exe" {
			text := s.translation("MTA:SA is not in foreground!", "textFeedback", "commands", "exitMta", "notInForeground")
			speech := s.translation("MTA:SA is not in foreground!", "speechFeedback", "commands", "exitMta", "notInForeground")
			s.log(text, "Warning", false)
			s.speakFeedback(speech)
			return
		}
		if err := s.typeOutput("exit", true); err != nil {
			s.log("Could not send MTA exit command: "+err.Error(), "Error", false)
		}

	case "parancsok", "commands", "cmd", "cmds", "listcmds", "listcmd", "commandlist":
		s.log("Commands: activeWindow, exit, mtaMode, showActiveButtons, exitMta, update, macro:<handler>", "Info", false)

	case "frissítés", "!", "up", "update", "updateapp":
		s.log("The Wails updater has not been migrated yet.", "Warning", false)
		s.speakFeedback(s.translation(
			"The updater is not available in this build yet.",
			"speechFeedback", "commands", "updateApp", "notAvailable",
		))

	default:
		s.speakFeedback(s.translation("Unknown command!", "speechFeedback", "commandHandler", "unknownCommand"))
		s.log(s.translation("Unknown command!", "textFeedback", "commandHandler", "unknownCommand"), "Warning", false)
	}
}
func macroHandlerMatches(left, right string) bool {
	normalize := func(value string) string {
		return strings.Map(func(character rune) rune {
			if unicode.IsSpace(character) || unicode.IsPunct(character) {
				return -1
			}
			return character
		}, value)
	}
	left = normalize(left)
	right = normalize(right)
	return left != "" && strings.EqualFold(left, right)
}

func findMacro(macros []Macro, handler string) (Macro, bool) {
	for _, macro := range macros {
		if macroHandlerMatches(macro.Handler, handler) {
			return macro, true
		}
	}
	return Macro{}, false
}

func (s *DesktopService) expandInlineMacros(text string, depth int) string {
	config := s.configSnapshot()
	prefix := stringValue(nestedMap(config, "commands")["prefix"])
	splitter := stringValue(nestedMap(config, "commands")["splitter"])
	if prefix == "" {
		prefix = "!"
	}
	if splitter == "" {
		splitter = ":"
	}
	pattern := "\\{" + regexp.QuoteMeta(prefix) + "(?:makró|makrók|szöveg|szövegek|macro|macros|text|texts)" + regexp.QuoteMeta(splitter) + "([^{}]+)\\}"
	re := regexp.MustCompile("(?i)" + pattern)
	if depth >= 8 {
		// Remove only unresolved recursive references; preserve surrounding text.
		return re.ReplaceAllString(text, "")
	}
	return re.ReplaceAllStringFunc(text, func(match string) string {
		parts := re.FindStringSubmatch(match)
		if len(parts) < 2 {
			return match
		}
		if macro, found := findMacro(s.macrosSnapshot(), parts[1]); found {
			return s.expandInlineMacros(macro.Text, depth+1)
		}
		return ""
	})
}

// deleteRemovedOutputOptions drops settings left in older config files.
func deleteRemovedOutputOptions(config map[string]any) {
	output := nestedMap(config, "output")
	delete(output, "animated")
	delete(output, "partial")
}

func (s *DesktopService) typeOutput(text string, isCommand bool) error {
	config := s.configSnapshot()
	others := nestedMap(config, "others")
	mtaMode := boolValue(others["mtaConsoleInputMode"])

	segments := splitText(text, 90)
	for _, segment := range segments {
		if mtaMode || isCommand {
			if err := s.platform.SendKey("f8"); err != nil {
				return err
			}
		}
		if err := s.platform.TypeText(segment); err != nil {
			return err
		}
		if mtaMode || isCommand {
			if err := s.platform.SendKey("enter"); err != nil {
				return err
			}
			if err := s.platform.SendKey("f8"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *DesktopService) typeMacroText(text string) error {
	config := s.configSnapshot()
	others := nestedMap(config, "others")
	mtaMode := boolValue(others["mtaConsoleInputMode"])


	if mtaMode {
		if err := s.platform.SendKey("f8"); err != nil {
			return err
		}
	}

	tokenPattern := regexp.MustCompile(`\{([^{}]+)\}`)
	last := 0
	for _, match := range tokenPattern.FindAllStringSubmatchIndex(text, -1) {
		if match[0] > last {
			if err := s.typeMacroLiteral(text[last:match[0]]); err != nil {
				return err
			}
		}

		token := text[match[2]:match[3]]
		if err := s.typeMacroToken(token); err != nil {
			return err
		}
		last = match[1]
	}

	if last < len(text) {
		if err := s.typeMacroLiteral(text[last:]); err != nil {
			return err
		}
	}

	if mtaMode {
		if err := s.platform.SendKey("enter"); err != nil {
			return err
		}
		return s.platform.SendKey("f8")
	}
	return nil
}

func (s *DesktopService) typeMacroLiteral(text string) error {
	for _, segment := range splitText(text, 90) {
		if err := s.platform.TypeText(segment); err != nil {
			return err
		}
	}
	return nil
}

func (s *DesktopService) typeMacroToken(token string) error {
	name := strings.ToLower(token)

	literals := map[string]string{
		"comma": ",",
		"minus": "-",
		"period": ".",
		"semicolon": ";",
		"equals": "=",
		"slash": "/",
		"backslash": "\\",
		"curlybracketopen": "{",
		"curlybracketclosed": "}",
		"bracketopen": "(",
		"bracketclosed": ")",
		"squarebracketopen": "[",
		"squarebracketclosed": "]",
	}
	if literal, ok := literals[name]; ok {
		return s.typeMacroLiteral(literal)
	}

	config := s.configSnapshot()
	commandPrefix := stringValue(nestedMap(config, "commands")["prefix"])
	if commandPrefix == "" {
		commandPrefix = "!"
	}
	if strings.HasPrefix(token, commandPrefix) {
		s.executeCommand(token, true)
		return nil
	}

	keyTokens := map[string]string{
		"backspace": "backspace",
		"tab": "tab",
		"enter": "enter",
		"capslock": "capslock",
		"escape": "escape",
		"space": "space",
		"pageup": "pageup",
		"pagedown": "pagedown",
		"end": "end",
		"home": "home",
		"insert": "insert",
		"delete": "delete",
		"ctrl": "ctrl",
		"alt": "alt",
		"shift": "shift",
		"win": "win",
		"scrolllock": "scrolllock",
		"printscreen": "printscreen",
		"pausebreak": "pausebreak",
	}
	for i := 1; i <= 24; i++ {
		key := "f" + strconv.Itoa(i)
		keyTokens[key] = key
	}
	for _, key := range []string{
		"0", "1", "2", "3", "4", "5", "6", "7", "8", "9",
		"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m",
		"n", "o", "p", "q", "r", "s", "t", "u", "v", "w", "x", "y", "z",
	} {
		keyTokens[key] = key
	}

	if key, ok := keyTokens[name]; ok {
		return s.platform.SendKey(key)
	}

	switch name {
	case "é", "ó", "ü", "ö", "ő", "ű", "ú", "á", "í":
		return s.typeMacroLiteral(name)
	}
	return nil
}

func splitText(text string, maxRunes int) []string {
	if maxRunes <= 0 {
		return []string{text}
	}

	runes := []rune(text)
	var result []string
	for len(runes) > maxRunes {
		cut := 0
		for i := maxRunes; i > 0; i-- {
			if unicode.IsSpace(runes[i]) {
				cut = i
				break
			}
		}
		if cut == 0 {
			for i := maxRunes; i < len(runes); i++ {
				if unicode.IsSpace(runes[i]) {
					cut = i
					break
				}
			}
		}
		if cut == 0 {
			// An unbroken word cannot be kept under the limit without splitting it.
			return append(result, string(runes))
		}

		result = append(result, string(runes[:cut]))
		runes = runes[cut:]
	}
	if len(runes) > 0 {
		result = append(result, string(runes))
	}
	return result
}

func (s *DesktopService) speakFeedback(text string) {
	config := s.configSnapshot()
	feedback := nestedMap(config, "feedback")
	speech := nestedMap(feedback, "speech")
	if !boolValue(speech["enabled"]) {
		return
	}
	if err := s.platform.Speak(text); err != nil {
		s.log("Speech synthesis unavailable: "+err.Error(), "Warning", true)
	}
}
