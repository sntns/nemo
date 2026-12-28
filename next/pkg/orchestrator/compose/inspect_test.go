package compose

import (
	"maps"
	"testing"
)

// The up compares these labels with those of the declaration. One too many is a warning at
// every up.
func TestListDeclaredLabelsOfFormerVolume(t *testing.T) {
	foundLabels := map[string]string{
		"backup":                     "daily",
		"io.nemo.stack":              "shop",
		"io.nemo.bundle":             "database",
		"io.nemo.version":            "1.0.0",
		"io.nemo.revision":           "01JFX",
		"io.nemo.orchestrator":       "compose",
		"com.docker.compose.project": "shop",
		"com.docker.compose.volume":  "data",
	}

	declaredLabels := listDeclaredLabels(foundLabels)

	expectedLabels := map[string]string{"backup": "daily"}
	if !maps.Equal(declaredLabels, expectedLabels) {
		t.Errorf("expected the labels %v, got %v", expectedLabels, declaredLabels)
	}
}
