package errdefs_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

func TestDiagnosticsText(t *testing.T) {
	diagnostics := errdefs.Diagnostics{
		errdefs.NewErrorDiagnostic("installation:api", errdefs.ErrPrecondition, "its %s ran on %s", "upgrade", "swarm k2x9").
			WithDetail("Give it again.\nThen run up.").
			WithRemedy(errdefs.Remedy{
				Code:   errdefs.RemedyReadRunResult,
				Stack:  "shop",
				Target: "swarm k2x9",
			}),
		{Severity: errdefs.SeverityWarning, Summary: "its images stay"},
	}

	expectedText := `installation api: its upgrade ran on swarm k2x9
  Give it again.
  Then run up.
warning: its images stay`
	if diagnostics.Error() != expectedText {
		t.Errorf("expected %q, got %q", expectedText, diagnostics.Error())
	}

	diagnosticsJSON, err := json.Marshal(diagnostics)
	if err != nil {
		t.Fatal(err)
	}
	expectedJSON := `[{"severity":"error","subject":"installation:api","summary":"its upgrade ran on swarm k2x9","detail":"Give it again.\nThen run up.","remedy":{"code":"read run result","stack":"shop","target":"swarm k2x9"}},{"severity":"warning","summary":"its images stay"}]`
	if string(diagnosticsJSON) != expectedJSON {
		t.Errorf("expected %s, got %s", expectedJSON, diagnosticsJSON)
	}
}

func TestDiagnosticsKinds(t *testing.T) {
	err := fmt.Errorf("planning: %w", errdefs.Diagnostics{
		{Severity: errdefs.SeverityError, Summary: "a stranger uses it", Kind: errdefs.ErrPrecondition},
		{Severity: errdefs.SeverityError, Summary: "no such version", Kind: errdefs.ErrNotFound},
	})
	if !errors.Is(err, errdefs.ErrPrecondition) {
		t.Error("expected an ErrPrecondition")
	}
	if !errors.Is(err, errdefs.ErrNotFound) {
		t.Error("expected an ErrNotFound")
	}
	if errors.Is(err, errdefs.ErrInvalid) {
		t.Error("expected no ErrInvalid")
	}
	if diagnostics := errdefs.AsDiagnostics(err); len(diagnostics) != 2 {
		t.Errorf("expected the two diagnostics, got %v", diagnostics)
	}
}

func TestAddRemedyDetails(t *testing.T) {
	diagnostics := errdefs.Diagnostics{
		{
			Severity: errdefs.SeverityError,
			Subject:  "api",
			Summary:  "credential token is given nowhere",
			Remedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveCredential,
				Installation: "api",
				Inputs:       []string{"token"},
			},
		},
		{
			Severity: errdefs.SeverityError,
			Summary:  "its images stay",
			Detail:   "Nothing removes them.",
			Remedy:   errdefs.Remedy{Code: errdefs.RemedyKeepImages},
		},
		{
			Severity: errdefs.SeverityError,
			Summary:  "no route to host",
		},
	}
	describeRemedy := func(remedy errdefs.Remedy) string {
		if remedy.Code == errdefs.RemedyGiveCredential {
			return "Pass --credential " + remedy.Inputs[0]
		}
		return ""
	}

	detailedDiagnostics := diagnostics.AddRemedyDetails(describeRemedy)

	expected := `api: credential token is given nowhere
  Pass --credential token
its images stay
  Nothing removes them.
no route to host`
	if detailedDiagnostics.Error() != expected {
		t.Errorf("expected %q, got %q", expected, detailedDiagnostics.Error())
	}
	if diagnostics[0].Detail != "" {
		t.Errorf("expected the original diagnostics unchanged, got the detail %q", diagnostics[0].Detail)
	}
}
