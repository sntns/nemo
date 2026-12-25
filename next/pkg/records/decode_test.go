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

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// A key that changes in the document needs another SchemaVersion. UPDATE_GOLDEN=1
// writes the golden file.
func TestStackJSON(t *testing.T) {
	stackRecords := &records.StackRecords{}
	fillValue(reflect.ValueOf(stackRecords).Elem())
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
