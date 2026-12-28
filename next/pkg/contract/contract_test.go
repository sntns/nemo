package contract_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

func TestParseBundleVersion(t *testing.T) {
	tests := []struct {
		name            string
		custom          map[string]any
		expectedVersion int
		expectedError   string
	}{
		{
			name:            "bundle of another tool",
			custom:          map[string]any{"io.example.tool": 1.0},
			expectedVersion: 0,
		},
		{
			name:            "same contract, read from a bundle.json",
			custom:          map[string]any{contract.VersionKey: float64(contract.Version)},
			expectedVersion: contract.Version,
		},
		{
			name:            "same contract, of a bundle just built",
			custom:          map[string]any{contract.VersionKey: contract.Version},
			expectedVersion: contract.Version,
		},
		{
			name:          "later contract",
			custom:        map[string]any{contract.VersionKey: float64(contract.Version + 1)},
			expectedError: "uses version 3 of the nemo contract, but this nemo uses version 2",
		},
		{
			name:          "contract that is not a number",
			custom:        map[string]any{contract.VersionKey: "latest"},
			expectedError: "uses version latest of the nemo contract",
		},
		{
			name:          "bundle of nemo 0.21",
			custom:        map[string]any{contract.ComposeKey: map[string]any{}},
			expectedError: "was built with nemo 0.21",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			version, err := contract.ParseBundleVersion("api", tc.custom)
			if version != tc.expectedVersion {
				t.Errorf("expected version %d, got %d", tc.expectedVersion, version)
			}
			if tc.expectedError == "" {
				if err != nil {
					t.Errorf("expected no error, got %v", err)
				}
				return
			}
			if !errors.Is(err, errdefs.ErrUnsupported) {
				t.Fatalf("expected ErrUnsupported, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.expectedError) {
				t.Errorf("expected %q in the error, got %v", tc.expectedError, err)
			}
		})
	}
}

// A bundle keeps the gill that it was built with: these names stay what it
// reads.
func TestContractNames(t *testing.T) {
	tests := []struct {
		name     string
		got      string
		expected string
	}{
		{name: "contract", got: contract.VersionKey, expected: "io.nemo.contract"},
		{name: "compose", got: contract.ComposeKey, expected: "io.nemo.compose"},
		{name: "orchestrator", got: contract.ParameterOrchestrator, expected: "nemo-orchestrator"},
		{name: "networks", got: contract.ParameterNetworks, expected: "nemo-networks"},
		{name: "volumes", got: contract.ParameterVolumes, expected: "nemo-volumes"},
		{name: "volume types", got: contract.ParameterVolumeTypes, expected: "nemo-volume-types"},
		{name: "registry auth", got: contract.ParameterRegistryAuth, expected: "nemo-registry-auth"},
		{name: "override", got: contract.ParameterOverride, expected: "nemo-override"},
		{name: "secrets of the override", got: contract.CredentialOverride, expected: "nemo-credentials"},
		{name: "timeout", got: contract.ParameterTimeout, expected: "nemo-timeout"},
		{name: "contract variable", got: contract.VersionEnv, expected: "NEMO_CONTRACT"},
		{name: "installer settings", got: contract.InstallerSettingsPath, expected: "/cnab/app/nemo/installer-settings"},
		{name: "index entry", got: contract.IndexEntry, expected: "index"},
		{name: "seal key entry", got: contract.RunKeyEntry, expected: "key"},
		{name: "gill that gill prepare copies", got: contract.GillPath, expected: "/nemo/bin/gill"},
		{name: "seal key file", got: contract.RunKeyPath, expected: "/nemo/bin/key"},
		{name: "run variable", got: contract.OutputsRunEnv, expected: "NEMO_RUN"},
		{name: "outputs variable", got: contract.OutputsEnv, expected: "NEMO_OUTPUTS"},
		{name: "gill of an image", got: contract.GillBinary, expected: "/gill"},
		{name: "node command", got: contract.NodeCommand, expected: "node"},
		{name: "node volumes", got: contract.NodeListVolumesCommand, expected: "volumes"},
		{name: "node volume removal", got: contract.NodeRemoveVolumeCommand, expected: "remove-volume"},
		{name: "node image removal", got: contract.NodeRemoveImageCommand, expected: "remove-image"},
		{name: "node variable", got: contract.NodeIDEnv, expected: "NEMO_NODE"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.expected {
				t.Errorf("expected %q, got %q", tc.expected, tc.got)
			}
		})
	}
	if contract.Version != 2 {
		t.Errorf("expected version 2, got %d", contract.Version)
	}
	if contract.OutputChunkSize != 5120 {
		t.Errorf("expected chunks of 5120 bytes, got %d", contract.OutputChunkSize)
	}
}

func TestContractDocuments(t *testing.T) {
	tests := []struct {
		name     string
		written  any
		expected string
	}{
		{
			name:     "installer settings",
			written:  contract.InstallerSettings{StackNetworks: []string{"shop_default"}, StackVolumes: []string{"shop_data"}, ForceRecreate: true},
			expected: `{"stackNetworks":["shop_default"],"stackVolumes":["shop_data"],"forceRecreate":true}`,
		},
		{
			name:     "volume",
			written:  contract.Volume{Name: "files", External: new(true), Driver: "nfs", Options: map[string]string{"o": "ro"}},
			expected: `{"name":"files","external":true,"driver":"nfs","options":{"o":"ro"}}`,
		},
		{
			name:     "node response",
			written:  contract.NodeResponse{NodeID: "n1", Volumes: map[string]string{"shop_data": "api"}, ErrorCode: contract.NodeErrorInUse, Error: "a container uses it"},
			expected: `{"nodeId":"n1","volumes":{"shop_data":"api"},"errorCode":"in use","error":"a container uses it"}`,
		},
		{
			name:     "node error codes",
			written:  []contract.NodeErrorCode{contract.NodeErrorInUse, contract.NodeErrorNotOwned, contract.NodeErrorFailed},
			expected: `["in use","not owned","failed"]`,
		},
		{
			name: "inputs index",
			written: contract.InputsIndex{Files: map[string]contract.InputFile{
				"/cnab/app/tfvars": {PreparedPath: "files/0", Chunks: []contract.InputChunk{{Secret: "in-0", Key: "file.0.0"}}},
			}},
			expected: `{"files":{"/cnab/app/tfvars":{"preparedPath":"files/0","chunks":[{"secret":"in-0","key":"file.0.0"}]}}}`,
		},
		{
			name:     "phase line",
			written:  contract.ProgressLine{Kind: contract.LineKindPhase, ID: "render", Status: "working"},
			expected: `{"kind":"phase","id":"render","status":"working"}`,
		},
		{
			name:     "service line",
			written:  contract.ProgressLine{Kind: contract.LineKindService, ID: "shop_api", Status: "working", Text: "1/2", Current: 1, Total: 2},
			expected: `{"kind":"service","id":"shop_api","status":"working","text":"1/2","current":1,"total":2}`,
		},
		{
			name:     "job line",
			written:  contract.ProgressLine{Kind: contract.LineKindJob, ID: "migrate", Status: "done"},
			expected: `{"kind":"job","id":"migrate","status":"done"}`,
		},
		{
			name:     "object line",
			written:  contract.ProgressLine{Kind: contract.LineKindObject, ID: "volume:shop_data", Status: "done"},
			expected: `{"kind":"object","id":"volume:shop_data","status":"done"}`,
		},
		{
			name:     "warning line",
			written:  contract.ProgressLine{Kind: contract.LineKindWarning, ID: "shop_api", Text: "no systemd"},
			expected: `{"kind":"warning","id":"shop_api","text":"no systemd"}`,
		},
		{
			name:     "error line",
			written:  contract.ProgressLine{Kind: contract.LineKindError, Error: "no such image"},
			expected: `{"kind":"error","error":"no such image"}`,
		},
		{
			name:     "unchanged line",
			written:  contract.ProgressLine{Kind: contract.LineKindUnchanged},
			expected: `{"kind":"unchanged"}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(tc.written)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.expected {
				t.Errorf("expected %s, got %s", tc.expected, got)
			}
		})
	}
}
