package main

import (
	"reflect"
	"strings"
	"testing"
)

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

func TestReplacePunctuation(t *testing.T) {
	got := replacePunctuation("Kettőspont vessző pont felkiáltójel")
	want := ": , . !"
	if got != want {
		t.Fatalf("replacePunctuation() = %q, want %q", got, want)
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

func TestSplitText(t *testing.T) {
	input := strings.Repeat("a", 86) + " " + strings.Repeat("ő🙂", 60)
	parts := splitText(input, 90)
	if len(parts) < 2 {
		t.Fatal("expected long text to be split")
	}

	var reconstructed []string
	for _, part := range parts {
		if len([]rune(part)) > 90 {
			t.Fatalf("segment has %d runes, maximum is 90", len([]rune(part)))
		}
		reconstructed = append(reconstructed, part)
	}
	if !reflect.DeepEqual(strings.Join(reconstructed, ""), strings.ReplaceAll(input, " ", "")) {
		t.Fatalf("split output did not preserve the source text")
	}
}
