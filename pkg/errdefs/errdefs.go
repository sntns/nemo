// Package errdefs has the kinds of error that every layer returns, for errors.Is,
// and the diagnostics that carry them. The kinds that containerd also has are its
// own values, so an error of the Docker client matches them too.
package errdefs

import (
	"errors"
	"fmt"

	cerrdefs "github.com/containerd/errdefs"
)

var (
	// ErrInvalid is an input that nemo cannot read or accept.
	ErrInvalid error = cerrdefs.ErrInvalidArgument
	// ErrNotFound is something that does not exist.
	ErrNotFound error = cerrdefs.ErrNotFound
	// ErrAlreadyExists is a name that is already used.
	ErrAlreadyExists error = cerrdefs.ErrAlreadyExists
	// ErrConflict is a plan that is out of date, or an object that is in use.
	ErrConflict error = cerrdefs.ErrConflict
	// ErrNotImplemented is something that nemo does not do yet.
	ErrNotImplemented error = cerrdefs.ErrNotImplemented
	// ErrPrecondition is something to do first: give a credential, wait for an
	// installer.
	ErrPrecondition error = cerrdefs.ErrFailedPrecondition
	// ErrUnavailable is a server that does not answer, or that says that it is broken.
	ErrUnavailable error = cerrdefs.ErrUnavailable
	// ErrIntegrity is content that is damaged or that does not have its digest, or
	// records that this nemo cannot read.
	ErrIntegrity error = cerrdefs.ErrDataLoss

	// ErrLocked is a lock that another nemo holds.
	ErrLocked = errors.New("locked")
	// ErrUnsupported is something that a plugin cannot do.
	ErrUnsupported = errors.New("unsupported")
)

// IsNotFound reports whether an error is ErrNotFound, or the same error of the
// Docker daemon.
func IsNotFound(err error) bool {
	return cerrdefs.IsNotFound(err)
}

// IsAlreadyExists reports whether an error is ErrAlreadyExists, or the same
// error of the Docker daemon.
func IsAlreadyExists(err error) bool {
	return cerrdefs.IsAlreadyExists(err)
}

// IsConflict reports whether an error is ErrConflict, or the same error of the
// Docker daemon.
func IsConflict(err error) bool {
	return cerrdefs.IsConflict(err)
}

// IsNotImplemented reports whether an error is ErrNotImplemented, or the same
// error of the Docker daemon.
func IsNotImplemented(err error) bool {
	return cerrdefs.IsNotImplemented(err)
}

// Errorf returns an error of this kind. The kind is not in its text.
func Errorf(kind error, format string, args ...any) error {
	return errorWithKind{
		kind: kind,
		err:  fmt.Errorf(format, args...),
	}
}

type errorWithKind struct {
	kind error
	err  error
}

func (e errorWithKind) Error() string {
	return e.err.Error()
}

func (e errorWithKind) Unwrap() []error {
	return []error{e.kind, e.err}
}
