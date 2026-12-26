package engine

import (
	"errors"
	"reflect"

	"github.com/sntns/nemo/next/internal/sanitize"
)

// sanitizeValue returns a copy of a value without the escape sequences of its texts. The
// texts may come from the records or from the target.
func sanitizeValue[T any](value T) T {
	return sanitize.Value(value, sanitize.Text)
}

// sanitizeError removes the escape sequences of the error of a method. Every exported
// method of the engine defers it.
func sanitizeError(err *error) {
	if *err != nil {
		*err = safeError{err: *err}
	}
}

type safeError struct {
	err error
}

func (s safeError) Error() string {
	return sanitize.Text(s.err.Error())
}

func (s safeError) Unwrap() error {
	return s.err
}

// As sanitizes what errors.As finds: diagnostics, an *ApplyError, a
// *records.LockError.
func (s safeError) As(target any) bool {
	if !errors.As(s.err, target) {
		return false
	}
	foundError := reflect.ValueOf(target).Elem()
	foundError.Set(reflect.ValueOf(sanitizeValue(foundError.Interface())))
	return true
}
