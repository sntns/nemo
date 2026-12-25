package memory_test

import (
	"testing"

	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/records/recordstest"
)

func TestBackend(t *testing.T) {
	recordstest.RunBackendSuite(t, func(*testing.T) func() records.Backend {
		backend := memory.New(nil)
		return func() records.Backend { return backend }
	})
}

func TestDocumentReturnsCopy(t *testing.T) {
	backend := memory.New([]byte("{}"))
	backend.Document()[0] = 'x'
	if string(backend.Document()) != "{}" {
		t.Fatalf("expected the document unchanged, got %q", backend.Document())
	}
}
