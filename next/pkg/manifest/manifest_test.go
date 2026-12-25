package manifest_test

import (
	"path/filepath"
	"testing"

	"github.com/sntns/nemo/next/pkg/manifest"
)

const shopManifest = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
records: s3://shop-records/stacks
networks:
  default: {}
  edge:
    external: true
    name: edge-of-the-host
credentials:
  - name: registry-token
    source:
      env: SHOP_REGISTRY_TOKEN
installations:
  - name: database
    bundle:
      version: 16.2.0
  - name: api
    bundle:
      version: 1.4.0
    parameters:
      log-level: info
      api-key:
        env: SHOP_API_KEY
    sensitive: [api-key]
    dependencies:
      db: database
  - name: legacy
    external:
      repository: vendor.example.com/legacy
`

// decodeAndValidate does what Load does, for a manifest in /stacks/shop.
func decodeAndValidate(text string) (*manifest.Manifest, error) {
	decodedManifest, err := manifest.Decode([]byte(text), "/stacks/shop")
	if err != nil {
		return nil, err
	}
	if err := decodedManifest.Validate(); err != nil {
		return nil, err
	}
	return decodedManifest, nil
}

func TestRecordsLocationIsAbsolute(t *testing.T) {
	stackManifest := manifest.Manifest{
		Records:       "state",
		BaseDirectory: "relative/dir",
	}

	location := stackManifest.RecordsLocation()

	if !filepath.IsAbs(location) {
		t.Errorf("expected an absolute path, got %q", location)
	}
}
