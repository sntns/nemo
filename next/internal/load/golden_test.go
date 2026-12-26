package load_test

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
)

// A network whose hash changes is made again, and a volume whose hash changes is
// refused.
func TestHash(t *testing.T) {
	bundle := newComposeBundle(t, `{
		"services": {"api": {"image": "api:1", "networks": ["back"]}},
		"networks": {"back": {"name": "mesh", "driver": "overlay", "internal": true, "driver_opts": {"encrypted": "", "mtu": "1400"}}},
		"volumes": {"data": {"name": "files", "driver": "nfs", "driver_opts": {"o": "addr=nas", "device": ":/files"}}}
	}`)

	resources, err := load.ComposeRenderer{}.Render(load.RenderRequest{
		StackName:      "shop",
		Bundle:         bundle,
		LookupVariable: func(string) (string, bool) { return "", true },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resources.Networks) != 1 || len(resources.Volumes) != 1 {
		t.Fatalf("expected a network and a volume, got %+v and %+v", resources.Networks, resources.Volumes)
	}

	tests := []struct {
		name string
		// declaration is what is hashed.
		declaration  string
		expectedHash string
		hash         string
	}{
		{
			name:         "network",
			declaration:  `{"kind":"network","name":"mesh","hash":"","driver":"overlay","internal":true,"options":{"encrypted":"","mtu":"1400"}}`,
			expectedHash: "sha256:332500caeb16ab659309f0810b20586dbf42af50fa9cad46e6895cfb6bf4916a",
			hash:         resources.Networks[0].Hash,
		},
		{
			name:         "volume",
			declaration:  `{"kind":"volume","name":"files","hash":"","driver":"nfs","options":{"device":":/files","o":"addr=nas"}}`,
			expectedHash: "sha256:e65e1a37dc066488ecfb53367982bda1ee5380ff50226c94fcbf148f0558aba6",
			hash:         resources.Volumes[0].Hash,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.hash != tc.expectedHash {
				t.Errorf("expected the hash %s, got %s", tc.expectedHash, tc.hash)
			}
			declarationHash := sha256.Sum256([]byte(tc.declaration))
			if tc.hash != "sha256:"+hex.EncodeToString(declarationHash[:]) {
				t.Errorf("expected the hash of %s, got another one", tc.declaration)
			}
		})
	}
}
