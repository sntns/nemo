package contract_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/contract"
)

func TestOutputReader(t *testing.T) {
	runKey := newRunKey(t)
	state := bytes.Repeat([]byte("state-"), 3*contract.OutputChunkSize)
	sealedLines, err := contract.SealOutputs(runKey, "01", map[string][]byte{
		"url":   []byte("postgres://db"),
		"state": state,
		"empty": {},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range sealedLines {
		if len(line) >= 8<<10 {
			t.Errorf("expected lines under 8 KiB, got one of %d bytes", len(line))
		}
		if strings.Contains(line, "postgres") || strings.Contains(line, "state-") {
			t.Errorf("expected no output in a sealed line, got %.60s", line)
		}
	}

	reader := contract.NewOutputReader(runKey, "01")
	reader.ReadLine("installing")
	for _, line := range sealedLines {
		reader.ReadLine(line)
	}
	outputs, lostOutputs := reader.CollectOutputs([]string{"url", "state", "empty", "never"})

	if !reader.IsComplete() {
		t.Error("expected the reader to be complete")
	}
	if len(lostOutputs) != 0 {
		t.Errorf("expected no lost output, got %v", lostOutputs)
	}
	if string(outputs["url"]) != "postgres://db" {
		t.Errorf("expected postgres://db for url, got %q", outputs["url"])
	}
	if !bytes.Equal(outputs["state"], state) {
		t.Errorf("expected the %d bytes of state, got %d others", len(state), len(outputs["state"]))
	}
	empty, ok := outputs["empty"]
	if !ok || len(empty) != 0 {
		t.Errorf("expected an empty output, got %q, %t", empty, ok)
	}
	if _, ok := outputs["never"]; ok {
		t.Error("expected nothing for an output that the bundle did not write")
	}
}

func TestIsSealedOutput(t *testing.T) {
	sealedLines, err := contract.SealOutputs(newRunKey(t), "01", map[string][]byte{"url": []byte("https://a")})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range sealedLines {
		if !contract.IsSealedOutput(line) {
			t.Errorf("expected a sealed output: %s", line)
		}
	}
	if contract.IsSealedOutput("installing") {
		t.Error("expected a line of the installer not to be a sealed output")
	}
}

func TestSealOutputsWithoutKey(t *testing.T) {
	_, err := contract.SealOutputs(nil, "01", map[string][]byte{"url": nil})
	if err == nil {
		t.Error("expected an error")
	}
}

// An output that is damaged is lost: it never has a wrong value.
func TestCollectOutputsLost(t *testing.T) {
	runKey := newRunKey(t)
	// The outputs are sealed by name: three lines of state, one of url, then the
	// last line.
	lines, err := contract.SealOutputs(runKey, "01", map[string][]byte{
		"url":   []byte("https://a"),
		"state": bytes.Repeat([]byte{7}, 2*contract.OutputChunkSize+1),
	})
	if err != nil {
		t.Fatal(err)
	}
	otherLines, err := contract.SealOutputs(runKey, "01", map[string][]byte{
		"state": bytes.Repeat([]byte{8}, 2*contract.OutputChunkSize+1),
	})
	if err != nil {
		t.Fatal(err)
	}
	changedLine := lines[1][:len(lines[1])-4] + "AAA="
	tests := []struct {
		name     string
		runKey   []byte
		run      string
		lines    []string
		expected []string
	}{
		{
			name:     "another key",
			runKey:   newRunKey(t),
			run:      "01",
			lines:    lines,
			expected: []string{"state", "url"},
		},
		{
			name:     "no key",
			runKey:   nil,
			run:      "01",
			lines:    lines,
			expected: []string{"state", "url"},
		},
		{
			name:     "another run",
			runKey:   runKey,
			run:      "02",
			lines:    lines,
			expected: []string{"state", "url"},
		},
		{
			name:     "no last line",
			runKey:   runKey,
			run:      "01",
			lines:    lines[:len(lines)-1],
			expected: []string{"state", "url"},
		},
		{
			name:     "missing chunk",
			runKey:   runKey,
			run:      "01",
			lines:    lines[1:],
			expected: []string{"state"},
		},
		{
			name:     "changed chunk",
			runKey:   runKey,
			run:      "01",
			lines:    slices.Concat(lines[:1], []string{changedLine}, lines[2:]),
			expected: []string{"state"},
		},
		{
			name:     "chunk of other outputs of the same run",
			runKey:   runKey,
			run:      "01",
			lines:    slices.Concat(otherLines[:1], lines[1:]),
			expected: []string{"state"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reader := contract.NewOutputReader(tc.runKey, tc.run)
			for _, line := range tc.lines {
				reader.ReadLine(line)
			}
			outputs, lostOutputs := reader.CollectOutputs([]string{"url", "state"})

			if !slices.Equal(lostOutputs, tc.expected) {
				t.Errorf("expected %v to be lost, got %v", tc.expected, lostOutputs)
			}
			for _, name := range lostOutputs {
				if _, ok := outputs[name]; ok {
					t.Errorf("expected %s to be either read or lost, got both", name)
				}
			}
		})
	}
}

// The log of a run that goes on may be read by a later nemo: these lines were
// sealed once, and have to open for ever.
func TestOutputReaderOfAnEarlierNemo(t *testing.T) {
	runKey := []byte("0123456789abcdef0123456789abcdef")
	lines := []string{
		"::nemo-output:: eyJvIjoidXJsIiwiaSI6MCwibiI6MX0= 1vWy1B93tIrEoQ/h6G8cPMYiBhbnJlXnyWx/0moYZmh+zoOS/ERWUwA=",
		"::nemo-outputs:: KAna+mT6bn6PAhPVs8jMO2aLnjtZTD1pfxE6+B7ceTG/BS4IxMev22ohtum9BYLkyFv/P9z4foUk5gkG6Yk4L7K/U7kGhF2zZVCRGCRD+0FsU0HWutQEp3UYfHH0ilTL+AADLDQXAnp2Ibi+WySRZDKCNuLhp57v6Uo6DYRJrfm8BA==",
	}
	reader := contract.NewOutputReader(runKey, "01B")
	for _, line := range lines {
		if !contract.IsSealedOutput(line) {
			t.Errorf("expected a sealed output: %s", line)
		}
		reader.ReadLine(line)
	}

	outputs, lostOutputs := reader.CollectOutputs([]string{"url"})

	if !reader.IsComplete() {
		t.Error("expected the reader to be complete")
	}
	if len(lostOutputs) != 0 {
		t.Errorf("expected no lost output, got %v", lostOutputs)
	}
	if string(outputs["url"]) != "postgres://db" {
		t.Errorf("expected postgres://db for url, got %q", outputs["url"])
	}
}
