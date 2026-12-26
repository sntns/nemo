package inputs_test

import (
	"testing"

	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/source"
)

// apiBundleJSON is a bundle that takes an input of every kind.
const apiBundleJSON = `{
	"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0",
	"invocationImages": [{"imageType": "docker", "image": "registry.example.com/shop/api:1.4.0-installer"}],
	"definitions": {
		"text": {"type": "string"}, "secret": {"type": "string", "writeOnly": true},
		"file": {"type": "string", "contentEncoding": "base64", "writeOnly": true}
	},
	"parameters": {
		"log-level": {"definition": "text", "destination": {"env": "LOG_LEVEL"}},
		"region": {"definition": "text", "destination": {"env": "REGION"}},
		"size": {"definition": "text", "destination": {"env": "SIZE"}, "applyTo": ["install", "upgrade"], "required": true},
		"password": {"definition": "secret", "destination": {"env": "PASSWORD"}},
		"certificate": {"definition": "file", "destination": {"path": "/certificate"}},
		"keep-data": {"definition": "text", "destination": {"env": "KEEP_DATA"}, "applyTo": ["uninstall"]},
		"state": {"definition": "text", "destination": {"path": "/state"}},
		"db-url": {"definition": "text", "destination": {"env": "DB_URL"}}
	},
	"credentials": {
		"token": {"env": "TOKEN", "required": true},
		"audit": {"env": "AUDIT", "applyTo": ["io.cnab.status"], "required": true}
	},
	"outputs": {"state": {"definition": "text", "path": "/cnab/app/outputs/state"}},
	"custom": {
		"io.cnab.dependencies": {"requires": {"db": {"bundle": "registry.example.com/shop/database"}}},
		"io.cnab.parameter-sources": {
			"state": {"priority": ["output"], "sources": {"output": {"name": "state"}}},
			"db-url": {"priority": ["dependencies.output"], "sources": {"dependencies.output": {"dependency": "db", "name": "url"}}}
		}
	}
}`

func decodeBundle(t *testing.T, bundleJSON string) load.RenderedBundle {
	t.Helper()
	bundle, err := load.DecodeBundle("docker://registry.example.com/shop/api:1.4.0", "registry.example.com/shop/api", "sha256:aa", []byte(bundleJSON))
	if err != nil {
		t.Fatal(err)
	}
	return load.RenderedBundle{Bundle: bundle}
}

func newLiteralValues(texts map[string]string) map[string]manifest.Value {
	values := map[string]manifest.Value{}
	for name, text := range texts {
		values[name] = manifest.NewLiteralValue(text)
	}
	return values
}

// fixture is the stack shop: the database gave its url, and the api kept its state.
type fixture struct {
	resolver inputs.Resolver
	// api is the installation in the manifest.
	api          *manifest.Installation
	stackRecords *records.StackRecords
	// resolvedSources are the sources that were read, in order.
	resolvedSources []string
}

func newFixture() *fixture {
	databaseURL := records.Value("postgres://nemo:s3cret@db")
	apiState := records.Value("its own state")
	stackManifest := &manifest.Manifest{
		Name: "shop",
		Installations: []manifest.Installation{
			{
				Name: "database",
			},
			{
				Name: "api",
				Parameters: newLiteralValues(map[string]string{
					"log-level":   "info",
					"size":        "1",
					"password":    "hunter2",
					"certificate": "PEM",
				}),
				Credentials: []manifest.Credential{
					{Name: "token", Source: manifest.Source{Key: "env", Value: "TOKEN"}},
				},
			},
		},
	}
	f := &fixture{
		api: &stackManifest.Installations[1],
		stackRecords: &records.StackRecords{
			Installations: map[string]*records.Installation{
				"database": {
					Outputs: map[string]records.Output{"url": {Value: &databaseURL}},
				},
				"api": {
					Outputs:      map[string]records.Output{"state": {Value: &apiState}},
					Dependencies: map[string]string{"db": "database"},
				},
			},
		},
	}
	f.resolver = inputs.Resolver{
		Manifest: stackManifest,
		Sources: inputs.NewCachedStore(source.Func(func(_, value string) (string, error) {
			f.resolvedSources = append(f.resolvedSources, value)
			return "value of " + value, nil
		})),
	}
	return f
}

// newInstallation returns the api as the manifest has it now, with this bundle.
func (f *fixture) newInstallation(t *testing.T, bundleJSON string) load.Installation {
	t.Helper()
	return load.Installation{
		ManifestInstallation: f.resolver.CallerInputs.MergeIntoInstallation(f.resolver.Manifest, "api"),
		Bundle:               decodeBundle(t, bundleJSON),
		Dependencies:         map[string]string{"db": "database"},
	}
}
