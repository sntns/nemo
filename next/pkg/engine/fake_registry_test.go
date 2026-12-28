package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

const databaseBundleJSON = `{
  "definitions": {
    "text": {"type": "string"}
  },
  "outputs": {
    "url": {
      "definition": "text",
      "path": "/cnab/app/outputs/url",
      "applyTo": ["install", "upgrade"]
    },
    "status": {
      "definition": "text",
      "path": "/cnab/app/outputs/status",
      "applyTo": ["io.cnab.status"]
    }
  },
  "actions": {
    "io.cnab.status": {"modifies": false}
  }
}`

const apiBundleJSON = `{
  "definitions": {
    "text": {"type": "string"},
    "level": {"type": "string", "default": "warn"}
  },
  "parameters": {
    "log-level": {
      "definition": "level",
      "destination": {"env": "LOG_LEVEL"}
    },
    "db-url": {
      "definition": "text",
      "destination": {"env": "DB_URL"},
      "applyTo": ["install", "upgrade"]
    }
  },
  "custom": {
    "io.cnab.dependencies": {
      "requires": {
        "db": {"bundle": "registry.example.com/shop/database"}
      }
    },
    "io.cnab.parameter-sources": {
      "db-url": {
        "priority": ["dependencies.output"],
        "sources": {
          "dependencies.output": {"dependency": "db", "name": "url"}
        }
      }
    }
  }
}`

// fakeRegistry is a registry in memory. A tag may move, a digest stays.
type fakeRegistry struct {
	mu sync.Mutex
	// bundles are those that have a tag, by address.
	bundles map[string]load.Bundle
	// digests are all the bundles that were pushed, by repository@digest.
	digests map[string]bundle.PulledBundle
}

// newShopRegistry returns a registry that has the bundles of shopManifest.
func newShopRegistry(t *testing.T) *fakeRegistry {
	registry := &fakeRegistry{}
	registry.pushBundle(t, "database", "16.2.0", decodeBundleDocument(t, databaseBundleJSON))
	registry.pushBundle(t, "api", "1.4.0", decodeBundleDocument(t, apiBundleJSON))
	return registry
}

func (r *fakeRegistry) Pull(_ context.Context, address, digest string) (bundle.PulledBundle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if digest == "" {
		taggedBundle, ok := r.bundles[address]
		if !ok {
			return bundle.PulledBundle{}, fmt.Errorf("%s: %w", address, errdefs.ErrNotFound)
		}
		return bundle.PulledBundle{
			Address: address,
			Digest:  taggedBundle.Digest,
			JSON:    taggedBundle.JSON,
			Images:  taggedBundle.Images,
		}, nil
	}

	parsedAddress, err := manifest.ParseAddress(address)
	if err != nil {
		return bundle.PulledBundle{}, err
	}
	pulledBundle, ok := r.digests[parsedAddress.Repository()+"@"+digest]
	if !ok {
		return bundle.PulledBundle{}, fmt.Errorf("%s@%s: %w", parsedAddress.Repository(), digest, errdefs.ErrNotFound)
	}
	return pulledBundle, nil
}

// pushBundle pushes a bundle that nemo built, which deploys one service of its name.
// The document has what is its own, and gets the rest here, with a compose document if it has
// none.
func (r *fakeRegistry) pushBundle(t *testing.T, name, version string, document map[string]any) {
	t.Helper()
	repository := "registry.example.com/shop/" + name
	address := "docker://" + repository + ":" + version

	document["schemaVersion"] = "1.2.0"
	document["name"] = name
	document["version"] = version
	document["invocationImages"] = []any{
		map[string]any{
			"imageType": "docker",
			"image":     repository + ":" + version + "-installer",
		},
	}
	custom, ok := document["custom"].(map[string]any)
	if !ok {
		custom = map[string]any{}
		document["custom"] = custom
	}
	custom["io.nemo.contract"] = 2
	if custom["io.nemo.compose"] == nil {
		custom["io.nemo.compose"] = newComposeExtension(name)
	}

	data, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	loadedBundle, err := load.DecodeBundle(address, repository, computeDigest(data), data)
	if err != nil {
		t.Fatal(err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.bundles == nil {
		r.bundles = map[string]load.Bundle{}
		r.digests = map[string]bundle.PulledBundle{}
	}
	r.bundles[address] = loadedBundle
	r.digests[repository+"@"+loadedBundle.Digest] = bundle.PulledBundle{
		Address: address,
		Digest:  loadedBundle.Digest,
		JSON:    data,
	}
}

// removeBundle removes a tag. The bundle can still be pulled by its digest.
func (r *fakeRegistry) removeBundle(address string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.bundles, address)
}

// newComposeExtension returns what nemo writes in a bundle that it builds, for one
// service.
func newComposeExtension(serviceName string) map[string]any {
	return map[string]any{
		"schemaVersion": "1.0.0",
		"compose": []any{
			map[string]any{
				"config": map[string]any{
					"services": map[string]any{
						serviceName: map[string]any{"image": serviceName},
					},
				},
			},
		},
	}
}

func computeDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
