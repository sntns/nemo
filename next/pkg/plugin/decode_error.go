package plugin

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"

	"github.com/cnabio/cnab-go/valuesource"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// newDecodeError returns the error of json for a value at a place of the
// manifest, in the words of a person who writes a manifest. expectedType is the
// type that the value is decoded into.
func newDecodeError(place string, err error, expectedType reflect.Type) errdefs.Diagnostics {
	if expectedType == reflect.TypeFor[*valuesource.Source]() || expectedType == reflect.TypeFor[valuesource.Source]() {
		return errdefs.NewInvalidFieldError(place, "expected a source: {env: NAME}, {path: FILE}, {command: COMMAND} or {value: VALUE}")
	}

	quotedKey, isUnknownKey := strings.CutPrefix(err.Error(), "json: unknown field ")
	if isUnknownKey {
		unknownKey, _ := strconv.Unquote(quotedKey) //nolint:errcheck // json quotes it
		return errdefs.NewInvalidFieldError(place, "unknown key %s", unknownKey)
	}

	var typeError *json.UnmarshalTypeError
	if !errors.As(err, &typeError) {
		return errdefs.NewInvalidFieldError(place, "%v", err)
	}
	// Field has the keys inside the value that lead to the mistake.
	if typeError.Field != "" {
		place += "." + typeError.Field
	}
	switch typeError.Type.Kind() {
	case reflect.String:
		return errdefs.NewInvalidFieldError(place, "expected a string")
	case reflect.Bool:
		return errdefs.NewInvalidFieldError(place, "expected true or false")
	case reflect.Int, reflect.Int32, reflect.Int64:
		return errdefs.NewInvalidFieldError(place, "expected a whole number")
	case reflect.Float32, reflect.Float64:
		return errdefs.NewInvalidFieldError(place, "expected a number")
	case reflect.Slice:
		return errdefs.NewInvalidFieldError(place, "expected a list")
	case reflect.Map, reflect.Struct:
		return errdefs.NewInvalidFieldError(place, "expected a mapping")
	}
	return errdefs.NewInvalidFieldError(place, "a %s is not allowed", typeError.Value)
}
