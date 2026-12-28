package kubernetes

import (
	"runtime/debug"
	"testing"
)

// The image of gill is published with the version of nemo, without the v of the Go module.
func TestFindNemoVersion(t *testing.T) {
	nemoModule := "github.com/sntns/nemo"
	tests := []struct {
		name      string
		buildInfo debug.BuildInfo
		expected  string
	}{
		{
			name:      "nemo of a release",
			buildInfo: debug.BuildInfo{Main: debug.Module{Path: nemoModule, Version: "v1.2.0"}},
			expected:  "1.2.0",
		},
		{
			name:      "nemo built from its sources",
			buildInfo: debug.BuildInfo{Main: debug.Module{Path: nemoModule, Version: "(devel)"}},
			expected:  "latest",
		},
		{
			name: "a program that uses nemo as a library",
			buildInfo: debug.BuildInfo{
				Main: debug.Module{Path: "example.com/provider", Version: "v3.0.0"},
				Deps: []*debug.Module{
					{Path: "example.com/other", Version: "v0.1.0"},
					{Path: nemoModule, Version: "v1.3.0"},
				},
			},
			expected: "1.3.0",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if version := findNemoVersion(&tc.buildInfo); version != tc.expected {
				t.Errorf("expected %s, got %s", tc.expected, version)
			}
		})
	}
}
