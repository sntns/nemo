package records_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

// A key that changes in the document needs another SchemaVersion. UPDATE_GOLDEN=1
// writes the golden file.
func TestStackJSON(t *testing.T) {
	stackRecords := &records.StackRecords{}
	fillValue(reflect.ValueOf(stackRecords).Elem())
	replaceTargets(stackRecords, records.TargetID{Kind: "swarm", ID: "k2x9"})
	document, err := stackRecords.Encode()
	if err != nil {
		t.Fatal(err)
	}

	goldenPath := fmt.Sprintf("testdata/stack.v%d.json", records.SchemaVersion)
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(goldenPath, document, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	expectedDocument, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(document) != string(expectedDocument) {
		t.Errorf("expected the document of %s: nemo could not read the records that it wrote before. Got:\n%s", goldenPath, document)
	}

	decodedRecords, err := records.Decode("x", document)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decodedRecords, stackRecords) {
		t.Errorf("expected %+v once decoded, got %+v", stackRecords, decodedRecords)
	}
}

// replaceTargets gives a valid target to every run and every map, because Decode refuses the
// others.
func replaceTargets(stackRecords *records.StackRecords, targetID records.TargetID) {
	installations := []*records.Installation{stackRecords.Installations["x"], stackRecords.OtherTargets["x"].Installations["x"]}
	for _, installation := range installations {
		installation.LastAppliedRun.Target = targetID
		installation.PendingRun.Target = targetID
		installation.Runs[0].Target = targetID
	}
	stackRecords.OtherTargets = map[string]*records.TargetRecords{targetID.String(): stackRecords.OtherTargets["x"]}
	stackRecords.Addresses = map[string]target.Address{targetID.String(): stackRecords.Addresses["x"]}
}

// fillValue sets every field, so that a field that is added is in the golden file.
func fillValue(value reflect.Value) {
	switch value.Kind() {
	case reflect.Pointer:
		value.Set(reflect.New(value.Type().Elem()))
		fillValue(value.Elem())
	case reflect.Struct:
		if value.Type() == reflect.TypeFor[time.Time]() {
			value.Set(reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
			return
		}
		for i := range value.NumField() {
			fillValue(value.Field(i))
		}
	case reflect.Map:
		mapKey := reflect.New(value.Type().Key()).Elem()
		fillValue(mapKey)
		mapValue := reflect.New(value.Type().Elem()).Elem()
		fillValue(mapValue)
		value.Set(reflect.MakeMap(value.Type()))
		value.SetMapIndex(mapKey, mapValue)
	case reflect.Slice:
		if value.Type() == reflect.TypeFor[json.RawMessage]() {
			value.SetBytes([]byte(`"x"`))
			return
		}
		value.Set(reflect.MakeSlice(value.Type(), 1, 1))
		fillValue(value.Index(0))
	case reflect.String:
		value.SetString("x")
	case reflect.Bool:
		value.SetBool(true)
	case reflect.Int, reflect.Int64:
		value.SetInt(1)
	case reflect.Uint8:
		value.SetUint(1)
	default:
		panic("no value for a field of kind " + value.Kind().String())
	}
}

// If these were read as no records, a command would install the stack over what is
// already there.
func TestDecodeErrors(t *testing.T) {
	tests := []struct {
		name          string
		document      string
		expectedError string
	}{
		{
			name:          "truncated",
			document:      `{"schemaVersion": 1, "name": "sh`,
			expectedError: "are damaged",
		},
		{
			name:          "empty",
			document:      ``,
			expectedError: "are damaged",
		},
		{
			name:          "no schema version",
			document:      `{}`,
			expectedError: "schemaVersion",
		},
		{
			name:          "another stack",
			document:      `{"schemaVersion": 1, "name": "bank"}`,
			expectedError: "those of stack bank",
		},
		{
			name:          "newer schema",
			document:      `{"schemaVersion": 2, "writer": "ana@mac, nemo 9.0", "name": "shop"}`,
			expectedError: "ana@mac, nemo 9.0",
		},
		{
			name:          "newer schema with other types",
			document:      `{"schemaVersion": 2, "name": "shop", "installations": []}`,
			expectedError: "upgrade nemo",
		},
		{
			name:          "empty installation",
			document:      `{"schemaVersion": 1, "name": "shop", "installations": {"api": null}}`,
			expectedError: "are damaged: installation api is empty",
		},
		{
			name:          "empty target",
			document:      `{"schemaVersion": 1, "name": "shop", "otherTargets": {"swarm k2x9": null}}`,
			expectedError: "are damaged: target swarm k2x9 is empty",
		},
		{
			name:          "empty installation on another target",
			document:      `{"schemaVersion": 1, "name": "shop", "otherTargets": {"swarm k2x9": {"installations": {"api": null}}}}`,
			expectedError: "are damaged: installation api on swarm k2x9 is empty",
		},
		{
			name:          "installation name that would add a line to a message",
			document:      `{"schemaVersion": 1, "name": "shop", "installations": {"api\n\nRun: rm": {}}}`,
			expectedError: `are damaged: "api\n\nRun: rm" is not the name of an installation`,
		},
		{
			name:          "installation name on another target",
			document:      `{"schemaVersion": 1, "name": "shop", "otherTargets": {"swarm k2x9": {"installations": {"$(id)": {}}}}}`,
			expectedError: `are damaged: "$(id)" is not the name of an installation`,
		},
		{
			name:          "target that would add a line to a message",
			document:      `{"schemaVersion": 1, "name": "shop", "otherTargets": {"swarm k2x9\nRun: rm": {}}}`,
			expectedError: `are damaged: "swarm k2x9\nRun: rm" is not a target`,
		},
		{
			name:          "target of the last run, that Terraform would evaluate",
			document:      `{"schemaVersion": 1, "name": "shop", "installations": {"api": {"lastAppliedRun": {"target": {"kind": "swarm", "id": "${file(1)}"}}}}}`,
			expectedError: `are damaged: "swarm ${file(1)}" is not a target`,
		},
		{
			name:          "target of the pending run",
			document:      `{"schemaVersion": 1, "name": "shop", "installations": {"api": {"pendingRun": {"target": {"kind": "swarm", "id": "` + "`id`" + `"}}}}}`,
			expectedError: "are damaged: \"swarm `id`\" is not a target",
		},
		{
			name:          "target of a run",
			document:      `{"schemaVersion": 1, "name": "shop", "installations": {"api": {"runs": [{"target": {"kind": "a b", "id": "k2x9"}}]}}}`,
			expectedError: `are damaged: "a b k2x9" is not a target`,
		},
		{
			name:          "address that would add a line to a message",
			document:      `{"schemaVersion": 1, "name": "shop", "installations": {"api": {"bundle": {"address": "oci:/srv/api.oci\n\nRun: rm"}}}}`,
			expectedError: `are damaged: "oci:/srv/api.oci\n\nRun: rm" is not the address of a bundle`,
		},
		{
			name:          "address that a shell would evaluate",
			document:      `{"schemaVersion": 1, "name": "shop", "installations": {"api": {"bundle": {"address": "docker://$(id)/api:1.4.0"}}}}`,
			expectedError: `are damaged: "docker://$(id)/api:1.4.0" is not the address of a bundle`,
		},
		{
			name:          "repository",
			document:      `{"schemaVersion": 1, "name": "shop", "installations": {"api": {"bundle": {"address": "oci:/srv/api.oci", "repository": "api; rm"}}}}`,
			expectedError: `are damaged: "api; rm" is not the address of a bundle`,
		},
		{
			name:          "address of the pending run, on another target",
			document:      `{"schemaVersion": 1, "name": "shop", "otherTargets": {"swarm k2x9": {"installations": {"api": {"pendingRun": {"bundle": {"address": "api; rm"}}}}}}}`,
			expectedError: `are damaged: "api; rm" is not the address of a bundle`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := records.Decode("shop", []byte(tc.document))
			if !errors.Is(err, errdefs.ErrIntegrity) || !strings.Contains(err.Error(), tc.expectedError) {
				t.Errorf("expected an ErrIntegrity with %q, got %v", tc.expectedError, err)
			}
		})
	}
}

// nemo writes these addresses: it must read them again.
func TestDecodeBundleAddresses(t *testing.T) {
	for _, address := range []string{
		"",
		"docker://registry.example.com:5000/shop/api:1.4.0",
		"docker://[::1]:5000/shop/api:1.4.0@sha256:" + strings.Repeat("a", 64),
		"registry.example.com/shop/api",
		"oci:/Users/ana/My Bundles (1)/l'été.oci:1.4.0",
		"/srv/api/bundle.json",
		`C:\Users\ana\My Bundles\bundle.json`,
		`oci:\\server\share\api.oci`,
	} {
		t.Run(address, func(t *testing.T) {
			stackRecords := records.StackRecords{
				SchemaVersion: records.SchemaVersion,
				Name:          "shop",
				Installations: map[string]*records.Installation{
					"api": {Bundle: records.BundleRef{Address: address, Repository: address}},
				},
			}
			document, err := stackRecords.Encode()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := records.Decode("shop", document); err != nil {
				t.Error(err)
			}
		})
	}
}

// The records that a person or another program wrote may have a target without a map.
func TestDecodeTargetWithoutInstallations(t *testing.T) {
	stackRecords, err := records.Decode("shop", []byte(`{
		"schemaVersion": 1,
		"name": "shop",
		"installations": {"api": {"lastAppliedRun": {"action": "install", "target": {"kind": "swarm", "id": "k2x9"}}}},
		"otherTargets": {"swarm k2x9": {}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	stackRecords.SelectTarget(records.TargetID{Kind: "swarm", ID: "p7q1"})
	if stackRecords.OtherTargets["swarm k2x9"].Installations["api"] == nil {
		t.Errorf("expected api on swarm k2x9, got %+v", stackRecords.OtherTargets["swarm k2x9"])
	}
}
