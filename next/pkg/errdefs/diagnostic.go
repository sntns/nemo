package errdefs

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Severity is the severity of a diagnostic.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

// Diagnostic is one problem, or one thing to know, like a diagnostic of
// Terraform.
type Diagnostic struct {
	Severity Severity `json:"severity"`
	// Subject is what the diagnostic is about: the stack, an installation, a
	// node of the plan, or a field of the manifest (target.tls.ca). A front end
	// without a manifest replaces that field with its own.
	Subject string `json:"subject,omitempty"`
	Summary string `json:"summary"`
	// Detail tells more. It is the same for every front end.
	Detail string `json:"detail,omitempty"`
	// Remedy is what to do. Each front end writes it in its own words, with
	// AddRemedyDetails.
	Remedy Remedy `json:"remedy,omitzero"`
	// Kind is the kind of the error, for errors.Is.
	Kind error `json:"-"`
}

// NewErrorDiagnostic returns a diagnostic of severity error and of this kind.
func NewErrorDiagnostic(subject string, kind error, format string, args ...any) Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Subject:  subject,
		Summary:  fmt.Sprintf(format, args...),
		Kind:     kind,
	}
}

// WithDetail returns a copy of the diagnostic with this detail.
func (d Diagnostic) WithDetail(detail string) Diagnostic {
	d.Detail = detail
	return d
}

// WithRemedy returns a copy of the diagnostic with this remedy.
func (d Diagnostic) WithRemedy(remedy Remedy) Diagnostic {
	d.Remedy = remedy
	return d
}

// nodeKindPrefix matches the kind in the ID of a node: "network:" in
// network:shop_back.
var nodeKindPrefix = regexp.MustCompile(`^([a-z]+):\b`)

func (d Diagnostic) Error() string {
	text := d.Summary
	if d.Subject != "" {
		// A person reads "network shop_back", not "network:shop_back".
		subject := nodeKindPrefix.ReplaceAllString(d.Subject, "$1 ")
		text = subject + ": " + text
	}
	if d.Detail != "" {
		text += "\n  " + strings.ReplaceAll(d.Detail, "\n", "\n  ")
	}
	return text
}

func (d Diagnostic) Unwrap() error {
	return d.Kind
}

// Diagnostics has all the diagnostics of an operation. nemo reports them
// together, so that the user does not discover them one by one.
type Diagnostics []Diagnostic

// NewInvalidFieldError returns an ErrInvalid about one field of the manifest.
func NewInvalidFieldError(field, format string, args ...any) Diagnostics {
	return Diagnostics{NewErrorDiagnostic(field, ErrInvalid, format, args...)}
}

// AsDiagnostics returns the diagnostics that an error wraps. If it wraps none,
// it returns one diagnostic made from the error.
func AsDiagnostics(err error) Diagnostics {
	if err == nil {
		return nil
	}
	var diagnostics Diagnostics
	if errors.As(err, &diagnostics) {
		return diagnostics
	}
	return Diagnostics{
		{
			Severity: SeverityError,
			Summary:  err.Error(),
			Kind:     err,
		},
	}
}

// Err returns the diagnostics as an error, or nil if there is none.
func (d Diagnostics) Err() error {
	if len(d) == 0 {
		return nil
	}
	return d
}

func (d Diagnostics) Error() string {
	hasError := false
	for _, diagnostic := range d {
		if diagnostic.Severity == SeverityError {
			hasError = true
		}
	}
	texts := []string{}
	for _, diagnostic := range d {
		text := diagnostic.Error()
		if hasError && diagnostic.Severity == SeverityWarning {
			text = "warning: " + text
		}
		texts = append(texts, text)
	}
	return strings.Join(texts, "\n")
}

func (d Diagnostics) Unwrap() []error {
	wrappedErrors := []error{}
	for _, diagnostic := range d {
		wrappedErrors = append(wrappedErrors, diagnostic)
	}
	return wrappedErrors
}

// AddRemedyDetails returns a copy where the detail of each diagnostic ends with
// the text of its remedy. The front end gives describeRemedy, which returns the
// text of a remedy, or "" if there is nothing to say.
func (d Diagnostics) AddRemedyDetails(describeRemedy func(Remedy) string) Diagnostics {
	detailedDiagnostics := slices.Clone(d)
	for i, diagnostic := range d {
		remedyText := describeRemedy(diagnostic.Remedy)
		if remedyText == "" || strings.Contains(diagnostic.Detail, remedyText) {
			continue
		}
		if diagnostic.Detail == "" {
			detailedDiagnostics[i].Detail = remedyText
			continue
		}
		detailedDiagnostics[i].Detail = diagnostic.Detail + "\n" + remedyText
	}
	return detailedDiagnostics
}
