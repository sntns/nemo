package testutil

import "testing"

func TestIsLocalAddress(t *testing.T) {
	tests := map[string]bool{
		"unix:///var/run/docker.sock":    true,
		"npipe:////./pipe/docker_engine": true,
		"tcp://10.0.0.4:2376":            false,
		"ssh://ops@example.com":          false,
		"tcp://127.0.0.1:2375":           false,
		"tcp://unix.example.com:2376":    false,
		"":                               false,
	}
	for address, expected := range tests {
		t.Run(address, func(t *testing.T) {
			if isLocal := isLocalAddress(address); isLocal != expected {
				t.Errorf("expected %t, got %t", expected, isLocal)
			}
		})
	}
}
