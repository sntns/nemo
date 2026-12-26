package installer

import (
	"errors"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/event"
)

// Problem is something in a compose project that the target cannot do. Path is
// its place in the compose document.
type Problem struct {
	Path    string
	Message string
}

func (p Problem) Error() string {
	if p.Path == "" {
		return p.Message
	}
	return p.Path + ": " + p.Message
}

// Problems collects the problems of a compose project: the errors, and the
// warnings about what the target ignores.
type Problems struct {
	// errors and warnings are pointers because WithPath returns other Problems that
	// add to the same lists.
	errors   *[]Problem
	warnings *[]Problem
	path     string
}

// NewProblems returns an empty collection, at the root of the document.
func NewProblems() Problems {
	return Problems{
		errors:   &[]Problem{},
		warnings: &[]Problem{},
	}
}

// WithPath returns the same collection for a path under this one. The problems
// added to what it returns have this path.
func (p Problems) WithPath(parts ...string) Problems {
	pathParts := slices.DeleteFunc(append([]string{p.path}, parts...), func(part string) bool {
		return part == ""
	})
	return Problems{
		errors:   p.errors,
		warnings: p.warnings,
		path:     strings.Join(pathParts, "."),
	}
}

// AddError adds an error.
func (p Problems) AddError(message string) {
	*p.errors = append(*p.errors, Problem{Path: p.path, Message: message})
}

// AddErrorIf adds an error if the condition is true.
func (p Problems) AddErrorIf(condition bool, message string) {
	if condition {
		p.AddError(message)
	}
}

// AddWarningIf adds a warning if the condition is true.
func (p Problems) AddWarningIf(condition bool, message string) {
	if condition {
		*p.warnings = append(*p.warnings, Problem{Path: p.path, Message: message})
	}
}

// Err returns all the errors as one, or nil if there is none.
func (p Problems) Err() error {
	var errs []error
	for _, problem := range *p.errors {
		errs = append(errs, problem)
	}
	return errors.Join(errs...)
}

// EmitWarnings emits an event for each warning.
func (p Problems) EmitWarnings(events event.Sink) {
	for _, problem := range *p.warnings {
		events.Emit(event.Event{
			Kind:     event.Warning,
			Resource: problem.Path,
			Text:     problem.Message,
		})
	}
}
