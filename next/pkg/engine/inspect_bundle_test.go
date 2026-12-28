package engine

import (
	"maps"
	"reflect"
	"testing"
)

// A front end asks a person for what the manifest must say of a bundle: the types of its
// volumes, and the parameters that no output gives.
func TestInspectBundleForManifest(t *testing.T) {
	world := newFakeWorld(t)
	world.bundles.pushBundle(t, "media", "1.0.0", decodeBundleDocument(t, `{
		"definitions": {"text": {"type": "string"}},
		"parameters": {
			"db-url": {"definition": "text", "destination": {"env": "DB_URL"}},
			"last-key": {"definition": "text", "destination": {"env": "LAST_KEY"}},
			"title": {"definition": "text", "destination": {"env": "TITLE"}}
		},
		"outputs": {
			"key": {"definition": "text", "path": "/cnab/app/outputs/key"}
		},
		"custom": {
			"io.cnab.dependencies": {
				"requires": {"db": {
					"bundle": "registry.example.com/shop/database",
					"version": {"ranges": ["16.x"], "prereleases": true}
				}}
			},
			"io.cnab.parameter-sources": {
				"db-url": {
					"priority": ["dependencies.output"],
					"sources": {"dependencies.output": {"dependency": "db", "name": "url"}}
				},
				"last-key": {
					"priority": ["output"],
					"sources": {"output": {"name": "key"}}
				}
			},
			"io.nemo.compose": {
				"schemaVersion": "1.0.0",
				"compose": [
					{"config": {"volumes": {
						"films": {"x-nemo-volume": {"type": "bulk"}},
						"cache": {}
					}}},
					{"config": {"volumes": {
						"index": {"x-nemo-volume": {"type": "fast"}},
						"covers": {"x-nemo-volume": {"type": "bulk"}},
						"tmp": null
					}}}
				]
			}
		}
	}`))

	bundleInfo, err := world.engine.InspectBundle(t.Context(), "docker://registry.example.com/shop/media:1.0.0")
	if err != nil {
		t.Fatal(err)
	}

	expectedTypes := map[string]string{"films": "bulk", "covers": "bulk", "index": "fast"}
	if !maps.Equal(bundleInfo.VolumeTypes, expectedTypes) {
		t.Errorf("expected the volume types %v, got %v", expectedTypes, bundleInfo.VolumeTypes)
	}
	if len(bundleInfo.Dependencies) != 1 {
		t.Fatalf("expected one dependency, got %+v", bundleInfo.Dependencies)
	}
	if err := bundleInfo.Dependencies[0].CheckVersion("16.2.0"); err != nil {
		t.Errorf("expected version 16.2.0 accepted, got %v", err)
	}
	if err := bundleInfo.Dependencies[0].CheckVersion("17.0.0"); err == nil {
		t.Error("expected version 17.0.0 refused")
	}
	if !bundleInfo.Dependencies[0].Prereleases {
		t.Error("expected the prereleases accepted")
	}
	defaultOutputs := map[string]*BundleOutputRef{}
	for _, parameter := range bundleInfo.Parameters {
		defaultOutputs[parameter.Name] = parameter.DefaultOutput
	}
	expectedOutputs := map[string]*BundleOutputRef{
		"db-url":   {Dependency: "db", Output: "url"},
		"last-key": {Output: "key"},
		"title":    nil,
	}
	if !reflect.DeepEqual(defaultOutputs, expectedOutputs) {
		t.Errorf("expected the default outputs %v, got %v", expectedOutputs, defaultOutputs)
	}
}
