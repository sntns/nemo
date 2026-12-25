package errdefs_test

import (
	"errors"
	"fmt"
	"testing"

	cerrdefs "github.com/containerd/errdefs"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

func TestContainerdErrorIsNotFound(t *testing.T) {
	err := fmt.Errorf("no manifest in ./bundles: %w", cerrdefs.ErrNotFound)
	if !errors.Is(err, errdefs.ErrNotFound) {
		t.Error("expected an ErrNotFound")
	}
	if errors.Is(err, errdefs.ErrConflict) {
		t.Error("expected no ErrConflict")
	}
}

// dockerNotFoundError is a not found error of the Docker client.
type dockerNotFoundError struct{}

func (dockerNotFoundError) Error() string { return "No such container: nemo-run.shop.api.01" }
func (dockerNotFoundError) NotFound()     {}

func TestDockerErrorIsNotFound(t *testing.T) {
	err := fmt.Errorf("inspect: %w", dockerNotFoundError{})
	if !errdefs.IsNotFound(err) {
		t.Error("expected IsNotFound to return true")
	}
}

func TestErrorf(t *testing.T) {
	wrappedError := errors.New("disk full")
	err := errdefs.Errorf(errdefs.ErrInvalid, "stack shop: %w", wrappedError)
	if expected := "stack shop: disk full"; err.Error() != expected {
		t.Errorf("expected %q, got %q", expected, err.Error())
	}
	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Error("expected an ErrInvalid")
	}
	if !cerrdefs.IsInvalidArgument(err) {
		t.Error("expected an invalid argument of containerd")
	}
	if !errors.Is(err, wrappedError) {
		t.Error("expected the wrapped error")
	}
}
