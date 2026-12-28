package engine

import (
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/s3"
	"github.com/sntns/nemo/next/pkg/records/s3/s3fake"
)

// Anybody who can write in the bucket chooses these names.
func TestListStacksInLocationSanitized(t *testing.T) {
	world := newFakeWorld(t)
	bucket := s3fake.New()
	world.engine.plugins.Records[s3.Scheme] = func(records.Location) (records.Store, error) {
		return s3.New(bucket, "example-state", "nemo"), nil
	}
	for _, key := range []string{"nemo/shop/stack.json", "nemo/\x1b[31mblog/stack.json"} {
		if err := bucket.PutObject(t.Context(), key, []byte("{}")); err != nil {
			t.Fatal(err)
		}
	}

	stackNames, err := world.engine.ListStacksInLocation(t.Context(), "s3://example-state/nemo")
	if err != nil {
		t.Fatal(err)
	}
	if expected := []string{"blog", "shop"}; !slices.Equal(stackNames, expected) {
		t.Errorf("expected %q, got %q", expected, stackNames)
	}
}
