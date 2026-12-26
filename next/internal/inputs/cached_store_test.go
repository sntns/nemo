package inputs_test

import (
	"slices"
	"testing"
)

// A one-time token can be read only once.
func TestCachedStoreReadsSourceOnce(t *testing.T) {
	f := newFixture()
	for range 2 {
		_, err := f.resolver.ResolveInputs(f.stackRecords, f.newInstallation(t, apiBundleJSON), "install")
		if err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(f.resolvedSources, []string{"TOKEN"}) {
		t.Errorf("expected TOKEN to be read once, got %v", f.resolvedSources)
	}
}
