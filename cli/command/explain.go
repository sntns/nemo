package command

import (
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/sntns/nemo/pkg/engine"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/labels"
	"github.com/sntns/nemo/pkg/records"
)

// ExplainError adds to an error what to do about it: flags to pass, or keys to
// write in the manifest. It leaves an error that is explained already.
func ExplainError(err error) error {
	var applyError *engine.ApplyError
	if errors.As(err, &applyError) {
		failedNodes := applyError.FailedNodes()
		if len(failedNodes) == 0 {
			return fmt.Errorf("%w. Run the same command again to continue.", applyError) //nolint:staticcheck,revive // a sentence for the user
		}
		message := "Fix the problem, then run the same command again."
		for _, failedNode := range failedNodes {
			for _, diagnostic := range errdefs.AsDiagnostics(failedNode.Err) {
				remedy := formatRemedy(diagnostic.Remedy)
				if remedy != "" {
					message += "\n  " + remedy
				}
			}
		}
		return fmt.Errorf("%w. %s", applyError, message)
	}

	var diagnostics errdefs.Diagnostics
	if errors.As(err, &diagnostics) {
		// If the text of the error is not that of its diagnostics, a caller has
		// wrapped them with its own explanation. Keep that one.
		if err.Error() != diagnostics.Error() {
			return err
		}
		return diagnostics.AddRemedyDetails(formatRemedy)
	}
	return err
}

// AddUnlockHint adds to the error of a locked stack the command that removes the
// lock. It does so only for a lock that remains when the nemo that holds it is
// killed. The file is the manifest given with -f, if any.
func AddUnlockHint(err error, file string) error {
	var lockError *records.LockError
	if !errors.As(err, &lockError) {
		return err
	}
	// If a caller has wrapped the lock error with its own explanation, keep it.
	if err.Error() != lockError.Error() {
		return err
	}
	if !lockError.OutlivesProcess {
		return err
	}
	stack := lockError.Stack
	if file != "" {
		stack = "-f " + quoteForShell(file)
	}
	return errdefs.Errorf(errdefs.ErrLocked, "stack %s is locked by %s\n  If that command is no longer running, remove the lock with: nemo stack unlock %s %s", lockError.Stack, lockError.DescribeHolder(), stack, lockError.Info.ID)
}

// AddUnlockHintWithRecords is AddUnlockHint for a stack that no saved manifest and no file
// gives: the command names the stack and the location of its records.
func AddUnlockHintWithRecords(err error, recordsLocation string) error {
	var lockError *records.LockError
	if !errors.As(err, &lockError) {
		return err
	}
	// If a caller has wrapped the lock error with its own explanation, keep it.
	if err.Error() != lockError.Error() {
		return err
	}
	if !lockError.OutlivesProcess {
		return err
	}
	return errdefs.Errorf(errdefs.ErrLocked, "stack %s is locked by %s\n  If that command is no longer running, remove the lock with: nemo stack unlock %s %s --records %s", lockError.Stack, lockError.DescribeHolder(), lockError.Stack, lockError.Info.ID, quoteForShell(recordsLocation))
}

// formatRemedy returns the flags to pass, or what to write in the manifest, to fix a problem.
func formatRemedy(remedy errdefs.Remedy) string {
	switch remedy.Code {
	case errdefs.RemedyGiveCredential:
		flags := []string{}
		for _, credential := range remedy.Inputs {
			flags = append(flags, "--credential "+quoteForShell(credential)+"=env:VARIABLE")
		}
		return fmt.Sprintf("Add %s to the credentials of the stack or of %s in the manifest, or pass %s.", strings.Join(remedy.Inputs, ", "), remedy.Installation, strings.Join(flags, " "))

	case errdefs.RemedyGiveCredentialAgain:
		flags := []string{}
		for _, credential := range remedy.Inputs {
			flags = append(flags, "--credential "+quoteForShell(credential)+"=env:VARIABLE")
		}
		return fmt.Sprintf("Pass %s, or add %s back to the credentials of the stack in the manifest until %s is uninstalled.", strings.Join(flags, " "), strings.Join(remedy.Inputs, ", "), remedy.Installation)

	case errdefs.RemedyGiveParameterAgain:
		flags := []string{}
		for _, parameter := range remedy.Inputs {
			flags = append(flags, "--param "+quoteForShell(parameter)+"=VALUE")
		}
		return fmt.Sprintf("Pass %s, or add %s back to the parameters of the stack in the manifest until %s is uninstalled.", strings.Join(flags, " "), strings.Join(remedy.Inputs, ", "), remedy.Installation)

	case errdefs.RemedyGiveOutput:
		return fmt.Sprintf("Add this output to external.outputs of installation %s in the manifest.", remedy.Installation)

	case errdefs.RemedyBindDependency:
		return fmt.Sprintf("Add dependencies: {%s: INSTALLATION} to installation %s in the manifest, to choose the installation that provides the dependency.", remedy.Dependency, remedy.Installation)

	case errdefs.RemedyKeepImages:
		return "Run the command without --rmi all, and remove the images on the target yourself."

	case errdefs.RemedyCopyBundle:
		return "To copy the bundle: nemo bundle copy " + quoteForShell(remedy.BundleAddress) + " docker://REGISTRY/REPOSITORY"

	case errdefs.RemedyRestoreInstaller:
		return fmt.Sprintf("If the bundle no longer exists anywhere, remove by hand the resources with the label %s=%s, then run nemo stack rm --force %s to remove the records of the whole stack.", labels.Installation, remedy.Installation, remedy.Stack)

	case errdefs.RemedyReadRunResult:
		targetFlag := strings.Replace(remedy.Target, " ", ":", 1)
		return fmt.Sprintf("Run nemo up on that target first, to read the result of the run. If %s no longer exists, run nemo stack rm %s --target %s --force, then check what the bundle created.", remedy.Target, remedy.Stack, targetFlag)

	case errdefs.RemedyUninstallFromTarget:
		return ExplainWarning(remedy, StackOptions{Name: remedy.Stack})

	case errdefs.RemedyFindRecords:
		return "Uninstall the stack where its records are: in the folder NEMO_HOME (by default ~/.nemo) of another user or computer, in a Terraform state, or in the location that a manifest gives in records. Or run nemo up, which records the installations here, then nemo down."

	default:
		return ""
	}
}

// quoteForShell quotes an argument of a command to copy, if a shell would read it otherwise.
// A Windows path may have a tilde in the middle, such as C:\Users\RUNNER~1.
func quoteForShell(argument string) string {
	if !strings.HasPrefix(argument, "~") && !strings.ContainsAny(argument, " \t\n?&*;|<>()$`\"'#=[]{}!") {
		return argument
	}
	if runtime.GOOS == "windows" {
		return quoteForWindows(argument)
	}
	return "'" + strings.ReplaceAll(argument, "'", `'\''`) + "'"
}

// quoteForWindows quotes an argument for cmd.exe and for PowerShell, since nemo does not know
// which one the user has.
func quoteForWindows(argument string) string {
	// PowerShell runs what is in $(...), even between double quotes. It also reads curly quotes
	// as straight ones.
	if !strings.ContainsAny(argument, "$`“”„‘’‚‛") {
		// cmd.exe does not know the single quote. Both read two double quotes as one.
		return `"` + strings.ReplaceAll(argument, `"`, `""`) + `"`
	}
	// No quote is right for both shells, and cmd.exe would run what follows such a character
	if strings.ContainsAny(argument, "&|<>^\"‘’‚‛") {
		return "ARGUMENT"
	}
	return "'" + strings.ReplaceAll(argument, "'", "''") + "'"
}
