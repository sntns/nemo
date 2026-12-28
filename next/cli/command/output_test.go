package command

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
)

func TestPrintResult(t *testing.T) {
	tests := []struct {
		name     string
		format   string
		expected string
	}{
		{name: "text", expected: "shop is up"},
		{name: "json", format: FormatJSON, expected: "[\n  \"api\"\n]\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			opts := OutputOptions{Format: tc.format}
			if err := opts.PrintResult(newTestCli(t, &out), []string{"api"}, "shop is up"); err != nil {
				t.Fatal(err)
			}
			if out.String() != tc.expected {
				t.Errorf("expected %q, got %q", tc.expected, out.String())
			}
		})
	}
}

func TestHandleError(t *testing.T) {
	refusedErr := errdefs.Diagnostics{{
		Severity: errdefs.SeverityError,
		Subject:  "installation:api",
		Summary:  "its credential token is not given",
		Kind:     errdefs.ErrPrecondition,
	}}
	applyErr := &engine.ApplyError{Result: &engine.Result{
		Plan: &plan.Plan{Stack: "shop"},
		Nodes: []plan.NodeResult{{
			ID:     "installation:api",
			Status: event.Failed,
			Error:  "no such image",
		}},
	}}
	tests := []struct {
		name     string
		format   string
		err      error
		expected string
	}{
		{name: "text, refused", err: refusedErr},
		{name: "text, failed on the way", err: applyErr},
		{
			name:     "json, refused",
			format:   FormatJSON,
			err:      refusedErr,
			expected: `"summary": "its credential token is not given"`,
		},
		{
			name:     "json, failed on the way",
			format:   FormatJSON,
			err:      applyErr,
			expected: `"error": "no such image"`,
		},
		{
			name:     "json, another error",
			format:   FormatJSON,
			err:      errors.New("the disk is full"),
			expected: `"error": "the disk is full"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			opts := OutputOptions{Format: tc.format}
			if err := opts.HandleError(newTestCli(t, &out), tc.err); err == nil {
				t.Error("expected an error, got none")
			}
			if tc.expected == "" && out.Len() > 0 {
				t.Errorf("expected nothing on stdout, got %q", out.String())
			}
			if !strings.Contains(out.String(), tc.expected) {
				t.Errorf("expected %q, got %q", tc.expected, out.String())
			}
		})
	}
}

func TestOutputFlags(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr bool
	}{
		{name: "json", args: []string{"--format", "json", "--progress", "json"}},
		{name: "plain", args: []string{"--progress", "plain"}},
		{name: "unknown format", args: []string{"--format", "yaml"}, wantErr: true},
		{name: "unknown progress", args: []string{"--format", "json", "--progress", "tty"}, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var opts OutputOptions
			flags := pflag.NewFlagSet("nemo", pflag.ContinueOnError)
			opts.AddFlags(flags)
			if err := flags.Parse(tc.args); (err != nil) != tc.wantErr {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}
