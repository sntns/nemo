package memory_test

import (
	"testing"

	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/records/recordstest"
)

func TestStore(t *testing.T) {
	recordstest.RunStoreSuite(t, func(*testing.T) func() records.Store {
		recordsStore := memory.New(nil)
		return func() records.Store { return recordsStore }
	})
}

func TestDocumentReturnsCopy(t *testing.T) {
	recordsStore := memory.New([]byte("{}"))
	recordsStore.Document()[0] = 'x'
	if string(recordsStore.Document()) != "{}" {
		t.Fatalf("expected the document unchanged, got %q", recordsStore.Document())
	}
}
