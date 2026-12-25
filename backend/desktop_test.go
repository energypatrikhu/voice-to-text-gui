package main

import (
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeKeyboardBackend(t *testing.T) {
	tests := []struct { name string; value any; want string }{
		{name:"Windows API",value:"winapi",want:"winapi"},
		{name:"Interception",value:"interception",want:"interception"},
		{name:"retired backend",value:"virtualhid",want:"winapi"},
		{name:"unknown backend",value:"unknown",want:"winapi"},
		{name:"unset backend",value:nil,want:"winapi"},
	}
	for _, test := range tests {
		t.Run(test.name,func(t *testing.T){
			if got:=normalizeKeyboardBackend(test.value);got!=test.want {
				t.Fatalf("normalizeKeyboardBackend(%v)=%q,want %q",test.value,got,test.want)
			}
		})
	}
}

func TestNormalizeTextInputMode(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  string
	}{
		{name: "typed", value: "typed", want: "typed"},
		{name: "pasted", value: "pasted", want: "pasted"},
		{name: "unknown", value: "unknown", want: "pasted"},
		{name: "unset", value: nil, want: "pasted"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := normalizeTextInputMode(test.value); got != test.want {
				t.Fatalf("normalizeTextInputMode(%v) = %q, want %q", test.value, got, test.want)
			}
		})
	}
}

func TestDefaultConfigUsesPastedTextMode(t *testing.T) {
	output := nestedMap(defaultConfig(), "output")
	if got := normalizeTextInputMode(output["textMode"]); got != "pasted" {
		t.Fatalf("default output text mode = %q, want pasted", got)
	}
	if _, exists := output["partial"]; exists {
		t.Fatal("removed partial output option remains in the default config")
	}
}

func TestKeyboardTimingDefaultsAndClamps(t *testing.T) {
	config := defaultConfig()
	input := nestedMap(config, "input")
	output := nestedMap(config, "output")

	if got := numberValue(input["delay"], -1); got != 30 {
		t.Fatalf("default input delay = %v, want 30 ms", got)
	}
	if got := numberValue(output["typingDelay"], -1); got != 0 {
		t.Fatalf("default typing delay = %v, want 0 ms", got)
	}

	input["delay"] = float64(-10)
	output["typingDelay"] = float64(5000)
	config["input"] = input
	config["output"] = output
	normalizeKeyboardTimingConfig(config)

	if got := numberValue(input["delay"], -1); got != 0 {
		t.Fatalf("negative input delay normalized to %v, want 0 ms", got)
	}
	if got := numberValue(output["typingDelay"], -1); got != maximumKeyboardDelayMS {
		t.Fatalf("oversized typing delay normalized to %v, want %d ms", got, maximumKeyboardDelayMS)
	}
}

func TestLegacyOutputCleanupRemovesObsoleteOptions(t *testing.T) {
	config := defaultConfig()
	output := nestedMap(config, "output")
	output["animated"] = true
	output["partial"] = true
	output["typingDelay"] = 42
	config["output"] = output

	deleteRemovedOutputOptions(config)

	output = nestedMap(config, "output")
	if got := numberValue(output["typingDelay"], -1); got != 42 {
		t.Fatalf("typing delay was removed or changed: %v", got)
	}
	for _, key := range []string{"animated", "partial"} {
		if _, exists := output[key]; exists {
			t.Fatalf("obsolete output option %q was not removed", key)
		}
	}
}

func TestMergeDefaults(t *testing.T) {
	defaults := map[string]any{
		"logs": map[string]any{"debug": true, "saveToFile": true},
		"input": map[string]any{"holdToActivate": true, "releaseTime": 60},
	}
	current := map[string]any{
		"logs": map[string]any{"debug": false},
		"input": map[string]any{"releaseTime": float64(30)},
		"legacy": "retained",
	}

	got := mergeDefaults(defaults, current)
	logs := nestedMap(got, "logs")
	input := nestedMap(got, "input")

	if boolValue(logs["debug"]) {
		t.Fatal("saved false value was not preserved")
	}
	if !boolValue(logs["saveToFile"]) {
		t.Fatal("missing default log option was not restored")
	}
	if numberValue(input["releaseTime"], 0) != 30 {
		t.Fatal("saved numeric value was not preserved")
	}
	if !boolValue(input["holdToActivate"]) {
		t.Fatal("missing default input option was not restored")
	}
	if got["legacy"] != "retained" {
		t.Fatal("unknown saved setting was not retained")
	}
}

func TestReplaceGameChatPrefix(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		mtaMode bool
		want    string
	}{
		{name: "radio", text: "rádió chat hello", want: "/r hello"},
		{name: "radio in console", text: "rádió chat hello", mtaMode: true, want: "r hello"},
		{name: "ordinary console text", text: "hello world", mtaMode: true, want: "say hello world"},
		{name: "already slash-prefixed console text", text: "/me waves", mtaMode: true, want: "me waves"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := replaceGameChatPrefix(test.text, test.mtaMode); got != test.want {
				t.Fatalf("replaceGameChatPrefix() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestReplaceGameChatPrefixUsesCustomMappings(t *testing.T) {
	mappings := []any{map[string]any{"prefix": "/custom", "phrases": []any{"hello there", "hello"}}}
	tests := []struct { name, text string; mtaMode bool; want string }{
		{name: "custom phrase", text: "hello there friend", want: "/custom friend"},
		{name: "case insensitive", text: "HELLO THERE friend", want: "/custom friend"},
		{name: "longest phrase wins", text: "hello there friend", want: "/custom friend"},
		{name: "console mode", text: "hello there friend", mtaMode: true, want: "custom friend"},
		{name: "unmatched text remains unchanged", text: "unmatched phrase", want: "unmatched phrase"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := replaceGameChatPrefixWithMappings(test.text, test.mtaMode, mappings)
			if got != test.want { t.Fatalf("replaceGameChatPrefixWithMappings() = %q, want %q", got, test.want) }
		})
	}
}

func TestDefaultGameChatPrefixMappingsAreConfigurable(t *testing.T) {
	config := defaultConfig()
	replacers := nestedMap(config, "replacers")
	mappings, ok := replacers["gameChatPrefixMappings"].([]any)
	if !ok || len(mappings) == 0 { t.Fatal("default game chat prefix mappings are missing") }
	normalizeGameChatPrefixMappings(config)
	got := replaceGameChatPrefixWithMappings("esemény történt", false, nestedMap(config, "replacers")["gameChatPrefixMappings"])
	if want := "/do történt"; got != want { t.Fatalf("default configurable mapping = %q, want %q", got, want) }
}

func TestSplitText(t *testing.T) {
	input := strings.Repeat("a", 86) + " " + strings.Repeat("ő🙂", 60)
	parts := splitText(input, 90)
	if len(parts) < 2 {
		t.Fatal("expected long text to be split")
	}

	var reconstructed []string
	for _, part := range parts {
		reconstructed = append(reconstructed, part)
	}
	if !reflect.DeepEqual(strings.Join(reconstructed, ""), input) {
		t.Fatalf("split output did not preserve the source text")
	}
	if len([]rune(parts[0])) != 86 {
		t.Fatalf("first segment ended inside a word: %d runes", len([]rune(parts[0])))
	}
}

func TestSplitTextKeepsLongWordsIntact(t *testing.T) {
	longWord := strings.Repeat("ő", 100)
	input := "start " + longWord + " end"
	parts := splitText(input, 10)
	if got := strings.Join(parts, ""); got != input {
		t.Fatalf("split output = %q, want %q", got, input)
	}
	for _, part := range parts {
		if strings.Contains(part, longWord) {
			return
		}
	}
	t.Fatal("long word was split across segments")
}

func TestSplitTextUsesUnicodeWhitespace(t *testing.T) {
	input := strings.Repeat("a", 8) + "\u00a0" + strings.Repeat("b", 8)
	parts := splitText(input, 10)
	if len(parts) != 2 || strings.Join(parts, "") != input {
		t.Fatalf("splitText() = %#v, want two intact segments", parts)
	}
}

func TestImportLegacyFile(t *testing.T) {
	root := t.TempDir()
	legacyDir := filepath.Join(root, "legacy", "Voice To Text")
	currentDir := filepath.Join(root, "current", "voice-to-text")

	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyConfig := []byte("{\"logs\":{\"debug\":false}}")
	legacyPath := filepath.Join(legacyDir, "config.json")
	if err := os.WriteFile(legacyPath, legacyConfig, 0o600); err != nil {
		t.Fatal(err)
	}

	service := &DesktopService{
		dataDir: currentDir,
		legacyDataDirs: []string{
			filepath.Join(root, "legacy", "voice-to-text"),
			legacyDir,
		},
	}
	service.importLegacyFile("config")

	importedPath := filepath.Join(currentDir, "config.json")
	imported, err := os.ReadFile(importedPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(imported) != string(legacyConfig) {
		t.Fatalf("imported config = %q, want %q", imported, legacyConfig)
	}
	if service.migratedFrom != legacyDir {
		t.Fatalf("migratedFrom = %q, want %q", service.migratedFrom, legacyDir)
	}

	// Import is one-time: an existing current config must never be overwritten.
	if err := os.WriteFile(importedPath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	service.importLegacyFile("config")
	current, err := os.ReadFile(importedPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != "{}" {
		t.Fatalf("existing current config was overwritten: %q", current)
	}

	// Migration copies settings; it must not delete the original Electron file.
	if _, err := os.Stat(legacyPath); err != nil {
		t.Fatalf("legacy config was removed: %v", err)
	}
}

func TestPrepareTranscriptOutputKeepsMTACommandArgumentsUnmodified(t *testing.T) {
	config := defaultConfig()
	replacers := nestedMap(config, "replacers")
	replacers["gameChatPrefixes"] = true
	config["replacers"] = replacers
	others := nestedMap(config, "others")
	others["mtaConsoleInputMode"] = true
	config["others"] = others

	got, isCommand := prepareTranscriptOutput("Fix.", "!macro:", config)
	if !isCommand {
		t.Fatal("macro shortcut should be identified as a command")
	}
	if want := "!macro: Fix."; got != want {
		t.Fatalf("command transcript = %q, want %q", got, want)
	}
}

func TestPrepareTranscriptOutputStillAddsMtaSayPrefixToOrdinarySpeech(t *testing.T) {
	config := defaultConfig()
	replacers := nestedMap(config, "replacers")
	replacers["gameChatPrefixes"] = true
	config["replacers"] = replacers
	others := nestedMap(config, "others")
	others["mtaConsoleInputMode"] = true
	config["others"] = others

	got, isCommand := prepareTranscriptOutput("Fix.", "", config)
	if isCommand {
		t.Fatal("ordinary speech must not be interpreted as a command")
	}
	if want := "say Fix."; got != want {
		t.Fatalf("ordinary MTA transcript = %q, want %q", got, want)
	}
}

func TestPrepareTranscriptOutputKeepsMTASettingsIndependent(t *testing.T) {
	tests := []struct {
		name             string
		gameChatPrefixes bool
		mtaConsoleMode   bool
		input            string
		want             string
	}{
		{
			name:             "chat prefixes work without console mode",
			gameChatPrefixes: true,
			input:            "rádió chat hello",
			want:             "/r hello",
		},
		{
			name:           "console mode works without chat prefixes",
			mtaConsoleMode: true,
			input:          "hello world",
			want:           "say hello world",
		},
		{
			name:             "both settings enabled",
			gameChatPrefixes: true,
			mtaConsoleMode:   true,
			input:            "rádió chat hello",
			want:             "r hello",
		},
		{
			name:   "both settings disabled",
			input:  "rádió chat hello",
			want:   "rádió chat hello",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := defaultConfig()
			replacers := nestedMap(config, "replacers")
			replacers["gameChatPrefixes"] = test.gameChatPrefixes
			config["replacers"] = replacers

			others := nestedMap(config, "others")
			others["mtaConsoleInputMode"] = test.mtaConsoleMode
			config["others"] = others

			got, isCommand := prepareTranscriptOutput(test.input, "", config)
			if isCommand {
				t.Fatal("speech should not be interpreted as an application command")
			}
			if got != test.want {
				t.Fatalf("prepareTranscriptOutput() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestFormatTranscriptForMTA(t *testing.T) {
	if got := formatTranscriptForMTA("ez hogy legyen", false); got != "ez hogy legyen" {
		t.Fatalf("non-MTA transcript should preserve Whisper punctuation = %q", got)
	}
	if got := formatTranscriptForMTA("say valami, de jó", true); got != "say valami de jó" {
		t.Fatalf("MTA console comma cleanup = %q", got)
	}
	if got := formatTranscriptForMTA("/me ezt, hagyja", true); got != "/me ezt, hagyja" {
		t.Fatalf("slash commands must not be modified = %q", got)
	}
}

func TestMacroOutputTextInMTAConsoleMode(t *testing.T) {
	tests := []struct {
		name  string
		macro Macro
		mta   bool
		want  string
	}{
		{name: "plain macro does not get say prefix", macro: Macro{Text: "hello world"}, mta: true, want: "hello world"},
		{name: "explicit slash prefix is retained without slash", macro: Macro{Prefix: "/me", Text: "waves"}, mta: true, want: "me waves"},
		{name: "non-MTA prefix is retained", macro: Macro{Prefix: "/me", Text: "waves"}, want: "/me waves"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := macroOutputText(test.macro, test.mta); got != test.want {
				t.Fatalf("macroOutputText() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestMacroHandlerMatchesWhitespacePunctuationAndCaseDifferences(t *testing.T) {
	macros := append(defaultMacros(), Macro{Handler: "Fix", Text: "fixed"})
	for _, spoken := range []string{
		"szép napot",
		"szép napot.",
		"szép-napot!",
		"FIX.",
		"F-i-x",
	} {
		if _, ok := findMacro(macros, spoken); !ok {
			t.Errorf("spoken handler %q did not match its configured macro", spoken)
		}
	}
	if macroHandlerMatches("   ...!!", "teszt") {
		t.Fatal("an empty normalized handler must never match")
	}
}

func TestInlineMacroExpansionMatchesWhitespaceInHandler(t *testing.T) {
	service := &DesktopService{
		config: defaultConfig(),
		macros: defaultMacros(),
	}

	got := service.expandInlineMacros("{!macro:szép napot.}", 0)
	want := "Szép napot kívánok, hogy tetszik lenni?"
	if got != want {
		t.Fatalf("expanded macro = %q, want %q", got, want)
	}
}

func TestRecursiveMacroExpansionStopsAtDepthLimit(t *testing.T) {
	service := &DesktopService{
		config: defaultConfig(),
		macros: []Macro{{Handler: "loop", Text: "before {!macro:loop} after"}},
	}
	got := service.expandInlineMacros("{!macro:loop}", 0)
	if strings.Contains(got, "{!macro:loop}") {
		t.Fatalf("recursive macro marker was not removed: %q", got)
	}
	if got == "" {
		t.Fatal("recursive macro expansion should retain its non-recursive text")
	}
}

func TestServeCustomAudioOnlyServesConfiguredFile(t *testing.T) {
	root := t.TempDir()
	audioPath := filepath.Join(root, "selected.mp3")
	audioData := []byte("not-a-real-mp3-but-sufficient-for-http-serving")
	if err := os.WriteFile(audioPath, audioData, 0o600); err != nil {
		t.Fatal(err)
	}

	config := defaultConfig()
	feedback := nestedMap(config, "feedback")
	sounds := nestedMap(feedback, "sounds")
	file := nestedMap(sounds, "file")
	file["filepath"] = audioPath
	sounds["file"] = file
	sounds["mode"] = "custom"
	feedback["sounds"] = sounds
	config["feedback"] = feedback

	service := &DesktopService{config: config}
	request := httptest.NewRequest("GET", "/__local_audio?path="+url.QueryEscape(audioPath), nil)
	response := httptest.NewRecorder()
	service.ServeCustomAudio(response, request)

	if response.Code != 200 {
		t.Fatalf("custom audio status = %d, want 200: %s", response.Code, response.Body.String())
	}
	if response.Body.String() != string(audioData) {
		t.Fatalf("custom audio body = %q, want %q", response.Body.String(), audioData)
	}

	unconfigured := filepath.Join(root, "other.mp3")
	request = httptest.NewRequest("GET", "/__local_audio?path="+url.QueryEscape(unconfigured), nil)
	response = httptest.NewRecorder()
	service.ServeCustomAudio(response, request)
	if response.Code != 404 {
		t.Fatalf("unconfigured custom audio status = %d, want 404", response.Code)
	}
}

func TestReadJSONSlicePreservesEmptyMacroList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "macros.json")
	if err := os.WriteFile(path, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := readJSONSlice(path)
	if got == nil {
		t.Fatal("an explicit empty JSON array should remain a non-nil empty macro list")
	}
	if len(got) != 0 {
		t.Fatalf("readJSONSlice returned %d macros, want 0", len(got))
	}
}

func TestLoadTranslationIncludesConsoleInput(t *testing.T) {
	for _, language := range []string{"en", "hu"} {
		t.Run(language, func(t *testing.T) {
			translations := loadTranslation(language)
			console := nestedMap(translations, "console")
			input := nestedMap(console, "input")

			if stringValue(input["placeholder"]) == "" {
				t.Fatal("console input placeholder was not loaded")
			}
			if stringValue(input["submit"]) == "" {
				t.Fatal("console input submit label was not loaded")
			}
		})
	}
}


func TestWindowAllowListEntryMatchesExecutableNameOrFullPath(t *testing.T) {
	activePath := filepath.Join("C:", "Program Files", "Example App", "example.exe")

	if !windowAllowListEntryMatches("EXAMPLE.EXE", "example.exe", activePath) {
		t.Fatal("executable basename should match case-insensitively")
	}
	if !windowAllowListEntryMatches(activePath, "example.exe", activePath) {
		t.Fatal("full executable path should match")
	}
	if windowAllowListEntryMatches(filepath.Join("D:", "Other", "example.exe"), "example.exe", activePath) {
		t.Fatal("a different full executable path must not match by basename")
	}
	if windowAllowListEntryMatches("other.exe", "example.exe", activePath) {
		t.Fatal("a different executable basename must not match")
	}
}
