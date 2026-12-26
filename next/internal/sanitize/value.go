package sanitize

import (
	"reflect"

	"github.com/sntns/nemo/next/pkg/records"
)

// Value returns a copy of a value in which cleanText has cleaned each text, the
// keys of the maps included. Bytes, the outputs (records.Value) and errors stay
// as they are.
func Value[T any](value T, cleanText func(string) string) T {
	var cleanedValue T
	reflect.ValueOf(&cleanedValue).Elem().Set(copyAndCleanValue(reflect.ValueOf(&value).Elem(), cleanText))
	return cleanedValue
}

func copyAndCleanValue(value reflect.Value, cleanText func(string) string) reflect.Value {
	cleanedValue := reflect.New(value.Type()).Elem()
	cleanedValue.Set(value)
	if value.Type() == reflect.TypeFor[records.Value]() {
		return cleanedValue
	}

	switch value.Kind() {
	case reflect.String:
		cleanedValue.SetString(cleanText(value.String()))

	case reflect.Interface:
		// An interface with methods is an error.
		if !value.IsNil() && value.NumMethod() == 0 {
			cleanedValue.Set(copyAndCleanValue(value.Elem(), cleanText))
		}

	case reflect.Pointer:
		if !value.IsNil() {
			cleanedValue.Set(reflect.New(value.Type().Elem()))
			cleanedValue.Elem().Set(copyAndCleanValue(value.Elem(), cleanText))
		}

	case reflect.Struct:
		for i := range value.NumField() {
			field := cleanedValue.Field(i)
			if field.CanSet() {
				field.Set(copyAndCleanValue(field, cleanText))
			}
		}

	case reflect.Slice:
		if !value.IsNil() && value.Type().Elem().Kind() != reflect.Uint8 {
			cleanedValue.Set(reflect.MakeSlice(value.Type(), value.Len(), value.Len()))
			for i := range value.Len() {
				cleanedValue.Index(i).Set(copyAndCleanValue(value.Index(i), cleanText))
			}
		}

	case reflect.Map:
		if !value.IsNil() {
			cleanedValue.Set(reflect.MakeMapWithSize(value.Type(), value.Len()))
			for key, element := range value.Seq2() {
				cleanedValue.SetMapIndex(copyAndCleanValue(key, cleanText), copyAndCleanValue(element, cleanText))
			}
		}
	}
	return cleanedValue
}
