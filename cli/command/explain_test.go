package command

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/sntns/nemo/pkg/engine"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
)

func TestExplainError(t *testing.T) {
	tests := []struct {
		name     string
		remedy   errdefs.Remedy
		expected string
	}{
		{
			name: "give a credential",
			remedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveCredential,
				Installation: "api",
				Inputs:       []string{"token"},
			},
			expected: "Add token to the credentials of the stack or of api in the manifest, or pass --credential token=env:VARIABLE.",
		},
		{
			name: "return a credential",
			remedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveCredentialAgain,
				Installation: "api",
				Inputs:       []string{"token"},
			},
			expected: "Pass --credential token=env:VARIABLE, or add token back to the credentials of the stack in the manifest until api is uninstalled.",
		},
		{
			name: "return a parameter whose name is not plain",
			remedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveParameterAgain,
				Installation: "api",
				Inputs:       []string{"url;id"},
			},
			expected: "Pass --param " + quoteForShell("url;id") + "=VALUE, or add url;id back to the parameters of the stack in the manifest until api is uninstalled.",
		},
		{
			name: "return two parameters",
			remedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveParameterAgain,
				Installation: "api",
				Inputs:       []string{"url", "key"},
			},
			expected: "Pass --param url=VALUE --param key=VALUE, or add url, key back to the parameters of the stack in the manifest until api is uninstalled.",
		},
		{
			name: "give an output",
			remedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveOutput,
				Installation: "database",
			},
			expected: "Add this output to external.outputs of installation database in the manifest.",
		},
		{
			name: "bind a dependency",
			remedy: errdefs.Remedy{
				Code:         errdefs.RemedyBindDependency,
				Installation: "api",
				Dependency:   "db",
			},
			expected: "Add dependencies: {db: INSTALLATION} to installation api in the manifest, to choose the installation that provides the dependency.",
		},
		{
			name:     "keep the images",
			remedy:   errdefs.Remedy{Code: errdefs.RemedyKeepImages},
			expected: "Run the command without --rmi all, and remove the images on the target yourself.",
		},
		{
			name: "read the end of a run",
			remedy: errdefs.Remedy{
				Code:   errdefs.RemedyReadRunResult,
				Stack:  "shop",
				Target: "swarm k2x9",
			},
			expected: "Run nemo up on that target first, to read the result of the run. If swarm k2x9 no longer exists, run nemo stack rm shop --target swarm:k2x9 --force",
		},
		{
			name:     "find the records",
			remedy:   errdefs.Remedy{Code: errdefs.RemedyFindRecords},
			expected: "Uninstall the stack where its records are",
		},
		{
			name: "copy a bundle, whose path has a space",
			remedy: errdefs.Remedy{
				Code:          errdefs.RemedyCopyBundle,
				Installation:  "api",
				BundleAddress: "oci:/srv/my bundles/api.oci",
			},
			expected: "To copy the bundle: nemo bundle copy " + quoteForShell("oci:/srv/my bundles/api.oci") + " docker://REGISTRY/REPOSITORY",
		},
		{
			name: "return the installer",
			remedy: errdefs.Remedy{
				Code:         errdefs.RemedyRestoreInstaller,
				Installation: "api",
				Stack:        "shop",
			},
			expected: "If the bundle no longer exists anywhere, remove by hand the resources with the label io.nemo.installation=api, then run nemo stack rm --force shop to remove the records of the whole stack.",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diagnostic := errdefs.NewErrorDiagnostic("api", errdefs.ErrPrecondition, "refused").WithRemedy(tc.remedy)

			err := ExplainError(errdefs.Diagnostics{diagnostic})
			if !strings.HasPrefix(err.Error(), "api: refused\n  "+tc.expected) {
				t.Errorf("expected %q, got %q", tc.expected, err)
			}
			if !errors.Is(err, errdefs.ErrPrecondition) {
				t.Errorf("expected errdefs.ErrPrecondition to remain in the error, got %v", err)
			}
			if secondError := ExplainError(err); secondError.Error() != err.Error() {
				t.Errorf("expected the remedy only once, got %q", secondError)
			}

			applyErr := ExplainError(newFailedApply(diagnostic))
			expected := "shop: api: refused. Fix the problem, then run the same command again.\n  " + tc.expected
			if !strings.HasPrefix(applyErr.Error(), expected) {
				t.Errorf("expected %q, got %q", expected, applyErr)
			}
		})
	}
}

// newFailedApply returns the error of an apply of shop whose installation api
// failed.
func newFailedApply(diagnostic errdefs.Diagnostic) *engine.ApplyError {
	node := plan.Node{
		ID:   "installation:api",
		Kind: plan.KindInstallation,
		Name: "api",
	}
	return &engine.ApplyError{Result: &engine.Result{
		Plan: &plan.Plan{Stack: "shop", Nodes: []plan.Node{node}},
		Nodes: []plan.NodeResult{{
			ID:     node.ID,
			Status: event.Failed,
			Error:  "refused",
			Err:    errdefs.Diagnostics{diagnostic},
		}},
	}}
}

func TestAddUnlockHint(t *testing.T) {
	lockErr := &records.LockError{
		Stack: "shop",
		Info:  records.LockInfo{ID: "7", Operation: "up", Who: "ana"},
	}
	if err := AddUnlockHint(lockErr, "shop.yaml"); err != error(lockErr) {
		t.Errorf("expected no unlock hint for a lock that ends with its process, got %q", err)
	}

	lockErr.OutlivesProcess = true
	expected := "\n  If that command is no longer running, remove the lock with: nemo stack unlock -f shop.yaml 7"
	if err := AddUnlockHint(lockErr, "shop.yaml"); !strings.HasSuffix(err.Error(), expected) {
		t.Errorf("expected %q, got %q", expected, err)
	}
}

func TestAddUnlockHintOfFileWithSpaces(t *testing.T) {
	lockErr := &records.LockError{
		Stack:           "shop",
		Info:            records.LockInfo{ID: "7", Operation: "up", Who: "ana"},
		OutlivesProcess: true,
	}
	expected := "nemo stack unlock -f " + quoteForShell("/srv/my stacks/shop.yaml") + " 7"
	if err := AddUnlockHint(lockErr, "/srv/my stacks/shop.yaml"); !strings.HasSuffix(err.Error(), expected) {
		t.Errorf("expected %q, got %q", expected, err)
	}
}

func TestAddUnlockHintWithRecords(t *testing.T) {
	lockErr := &records.LockError{
		Stack:           "shop",
		Info:            records.LockInfo{ID: "7", Operation: "up", Who: "ana"},
		OutlivesProcess: true,
	}
	tests := []struct {
		name             string
		recordsLocation  string
		expectedLocation string
	}{
		{name: "plain", recordsLocation: "s3://state/team", expectedLocation: "s3://state/team"},
		{name: "settings", recordsLocation: "s3://state/team?region=eu-west-3&profile=ops", expectedLocation: quoteForShell("s3://state/team?region=eu-west-3&profile=ops")},
		{name: "Windows", recordsLocation: `C:\nemo\records`, expectedLocation: `C:\nemo\records`},
		{name: "quote", recordsLocation: "/srv/ana's records", expectedLocation: quoteForShell("/srv/ana's records")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := AddUnlockHintWithRecords(lockErr, tc.recordsLocation)
			expected := "nemo stack unlock shop 7 --records " + tc.expectedLocation
			if !strings.HasSuffix(err.Error(), expected) {
				t.Errorf("expected %q, got %q", expected, err)
			}
		})
	}
}

func TestQuoteForWindows(t *testing.T) {
	tests := map[string]string{
		`C:\my stacks\shop.yaml`: `"C:\my stacks\shop.yaml"`,
		"a&b":                    `"a&b"`,
		`my "new" shop.yaml`:     `"my ""new"" shop.yaml"`,
		"oci:/$(calc.exe)":       "'oci:/$(calc.exe)'",
		`\\server\c$\my records`: `'\\server\c$\my records'`,
		"a”; calc; “":            "'a”; calc; “'",
		`C:\ana's $files`:        `'C:\ana''s $files'`,
		"oci:/$&calc":            "ARGUMENT",
		"a’; calc; ‘":            "ARGUMENT",
	}
	for argument, expected := range tests {
		t.Run(argument, func(t *testing.T) {
			if quoted := quoteForWindows(argument); quoted != expected {
				t.Errorf("expected %s, got %s", expected, quoted)
			}
		})
	}
}

func TestQuoteForShell(t *testing.T) {
	tests := map[string]string{
		"s3://state/nemo?a=b&c=d":     "'s3://state/nemo?a=b&c=d'",
		"/srv/ana's records":          `'/srv/ana'\''s records'`,
		"shop.yaml":                   "shop.yaml",
		`C:\Users\RUNNER~1\shop.yaml`: `C:\Users\RUNNER~1\shop.yaml`,
		"~ana/shop.yaml":              "'~ana/shop.yaml'",
		"my shop.yaml":                "'my shop.yaml'",
		"s3://state/nemo?region=x":    "'s3://state/nemo?region=x'",
		`my "new" shop.yaml`:          `'my "new" shop.yaml'`,
	}
	for argument, expected := range tests {
		t.Run(argument, func(t *testing.T) {
			if runtime.GOOS == "windows" {
				expected = argument
				if strings.ContainsAny(argument, " ?") || strings.HasPrefix(argument, "~") {
					expected = `"` + strings.ReplaceAll(argument, `"`, `""`) + `"`
				}
			}
			if quoted := quoteForShell(argument); quoted != expected {
				t.Errorf("expected %s, got %s", expected, quoted)
			}
		})
	}
}
