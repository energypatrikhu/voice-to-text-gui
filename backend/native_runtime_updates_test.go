package main

import "testing"

func TestCompareReleaseTags(t *testing.T) {
	tests := []struct {
		name      string
		installed string
		latest    string
		want      int
		wantErr   bool
	}{
		{name: "same release", installed: "v1.9.6", latest: "v1.9.6", want: 0},
		{name: "patch update", installed: "v1.9.6", latest: "v1.9.7", want: 1},
		{name: "minor update", installed: "v1.9.6", latest: "v1.10.0", want: 1},
		{name: "major update", installed: "v1.9.6", latest: "v2.0.0", want: 1},
		{name: "newer installed", installed: "v2.0.0", latest: "v1.99.99", want: -1},
		{name: "without v prefix", installed: "1.9.6", latest: "v1.9.6", want: 0},
		{name: "reject malformed tag", installed: "v1.9", latest: "v1.9.6", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := compareReleaseTags(test.installed, test.latest)
			if (err != nil) != test.wantErr {
				t.Fatalf("compareReleaseTags() error = %v, wantErr %t", err, test.wantErr)
			}
			if err == nil && got != test.want {
				t.Fatalf("compareReleaseTags() = %d, want %d", got, test.want)
			}
		})
	}
}

func TestNativeRuntimeVersionTag(t *testing.T) {
	if got := nativeRuntimeVersionTag("li-ruijie/whisper-cpp-win-vulkan@v1.9.6\n"); got != "v1.9.6" {
		t.Fatalf("nativeRuntimeVersionTag() = %q, want v1.9.6", got)
	}
}
