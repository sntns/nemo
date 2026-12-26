package engine

import (
	"testing"

	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

func TestUpRunHistory(t *testing.T) {
	tests := []struct {
		name             string
		history          int
		expectedRunCount int
	}{
		{
			name:             "manifest without a history",
			history:          0,
			expectedRunCount: manifest.DefaultHistory,
		},
		{
			name:             "history of two runs",
			history:          2,
			expectedRunCount: 2,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newFakeWorld(t)
			shop := Stack{
				Manifest:       decodeManifest(t, manifestWithoutAPI),
				RecordsBackend: memory.New(nil),
			}
			shop.Manifest.History = tc.history
			for range manifest.DefaultHistory + 2 {
				_, err := world.engine.Up(t.Context(), shop, UpOptions{})
				if err != nil {
					t.Fatal(err)
				}
			}

			stackRecords, _, err := world.engine.GetRecords(t.Context(), shop)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(stackRecords.Installations["database"].Runs); got != tc.expectedRunCount {
				t.Errorf("expected %d runs, got %d", tc.expectedRunCount, got)
			}
		})
	}
}
