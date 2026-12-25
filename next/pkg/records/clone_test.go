package records_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sntns/nemo/next/pkg/records"
)

// fillValue sets every field, so a map or a slice that is added to the records is
// also checked.
func TestCloneSharesNothing(t *testing.T) {
	original := &records.StackRecords{}
	fillValue(reflect.ValueOf(original).Elem())
	originalJSON, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}

	clone := original.Clone()
	if !reflect.DeepEqual(clone, original) {
		t.Fatalf("expected a clone like %+v, got %+v", original, clone)
	}
	clearMapsAndSlices(reflect.ValueOf(clone).Elem())

	unchangedJSON, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	if string(unchangedJSON) != string(originalJSON) {
		t.Fatalf("expected the original unchanged:\n%s\ngot:\n%s", originalJSON, unchangedJSON)
	}
}

// clearMapsAndSlices empties the maps and the slices that a value has at any
// depth. Nobody writes in a bundle.json, so its bytes are not cleared.
func clearMapsAndSlices(value reflect.Value) {
	switch value.Kind() {
	case reflect.Pointer:
		if !value.IsNil() {
			clearMapsAndSlices(value.Elem())
		}
	case reflect.Struct:
		for i := range value.NumField() {
			if value.Type().Field(i).IsExported() {
				clearMapsAndSlices(value.Field(i))
			}
		}
	case reflect.Map:
		for _, key := range value.MapKeys() {
			clearMapsAndSlices(value.MapIndex(key))
		}
		value.Clear()
	case reflect.Slice:
		if value.Type() == reflect.TypeFor[json.RawMessage]() {
			return
		}
		for i := range value.Len() {
			clearMapsAndSlices(value.Index(i))
		}
		value.Clear()
	}
}
