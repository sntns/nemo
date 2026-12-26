package engine

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
)

// newWorldWithFileParameter returns a world, and a stack that gives a file of this size to
// its installation certs. The file is binary, and it is no secret.
func newWorldWithFileParameter(t *testing.T, fileSize int) (*fakeWorld, Stack) {
	t.Helper()
	fileContent := make([]byte, fileSize)
	_, _ = rand.Read(fileContent)
	filePath := filepath.Join(t.TempDir(), "bundle.p12")
	err := os.WriteFile(filePath, fileContent, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	world := newFakeWorld(t)
	pushForeignBundle(t, world, "certs", "1.0.0", decodeBundleDocument(t, `{
		"definitions": {
			"text": {"type": "string"}
		},
		"parameters": {
			"bundle-p12": {
				"definition": "text",
				"destination": {"path": "/cnab/app/bundle.p12"}
			}
		},
		"outputs": {
			"fingerprint": {
				"definition": "text",
				"path": "/cnab/app/outputs/fingerprint"
			}
		}
	}`))
	world.driver.RegisterProgram("registry.example.com/shop/certs:1.0.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{Outputs: map[string][]byte{"fingerprint": []byte("ab:cd")}}
	})
	shop := Stack{Manifest: decodeManifest(t, `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: certs
    bundle:
      version: 1.0.0
    parameters:
      bundle-p12:
        path: `+filePath+`
`)}
	return world, shop
}

// A value that is not a text is recorded in another form than it is given, and compared
// as it is given.
func TestPlanUpOnChangeWithBinaryParameter(t *testing.T) {
	world, shop := newWorldWithFileParameter(t, 4<<10)
	onChange := UpOptions{Policy: plan.PolicyOnChange}
	_, err := world.engine.Up(t.Context(), shop, onChange)
	if err != nil {
		t.Fatal(err)
	}
	nextPlan, err := world.engine.PlanUp(t.Context(), shop, onChange)
	if err != nil {
		t.Fatal(err)
	}
	if len(nextPlan.Nodes) != 0 {
		t.Fatalf("expected no change, got %s", nextPlan)
	}
}

// The records of a run have the whole value.
func TestUpLargeFileParameter(t *testing.T) {
	world, shop := newWorldWithFileParameter(t, 3<<20)
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatalf("expected the up to succeed, got %v after %v", err, world.listActions())
	}
}
