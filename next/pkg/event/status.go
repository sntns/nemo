package event

import (
	"context"
	"errors"
)

// Status is the status of a step. The values are stable, and are those of docker
// compose.
type Status string

const (
	Working   Status = "working"
	Done      Status = "done"
	Unchanged Status = "unchanged"
	Failed    Status = "failed"
	NotRun    Status = "not run"
	Canceled  Status = "canceled"
)

// IsEnded reports whether this is the status of a step that has ended.
func (s Status) IsEnded() bool {
	return s != "" && s != Working
}

// StatusFromError returns the status of a step that returned this error. A step
// that was interrupted is canceled. A step that timed out has failed.
func StatusFromError(err error) Status {
	if err == nil {
		return Done
	}
	if errors.Is(err, context.Canceled) {
		return Canceled
	}
	return Failed
}
