package engine

import (
	"encoding/json"
	"testing"
)

// decodeBundleDocument returns a bundle.json, for pushBundle and pushForeignBundle.
// They add its name, its version and its installer image.
func decodeBundleDocument(t *testing.T, bundleJSON string) map[string]any {
	t.Helper()
	var document map[string]any
	err := json.Unmarshal([]byte(bundleJSON), &document)
	if err != nil {
		t.Fatal(err)
	}
	return document
}
