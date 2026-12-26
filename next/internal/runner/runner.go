// Package runner runs an installer, records its run, reads the result of a run
// that a killed nemo left, and removes the run object. What an installer prints is
// emitted on the event bus of the command. The bus also cleans the texts of a Result, and
// those of the errors that quote the driver or the installer.
package runner

import (
	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/records"
)

// Runner runs the installers of one command.
type Runner struct {
	Driver driver.Driver
	// Events is the event bus of the command. It knows the node of each run and its
	// secrets.
	Events *bus.Bus
	// Slots limits how many installers run at once. All the commands of an engine
	// share it. There is no limit if it is nil.
	Slots chan struct{}
	// DeadlineSetting is the setting of the manifest that gives the deadline of the
	// operations, for the message of an installer that ran for too long. It is empty if
	// no setting gives it.
	DeadlineSetting string
}

// Result is how a run ended.
type Result struct {
	driver.Exit
	// Status is Succeeded for the code 0, and Failed for any other. It is Canceled if the
	// installer was stopped because the command was interrupted, whatever the code. It is
	// Failed if the deadline passed, unless the installer had succeeded.
	Status records.RunStatus
	// Reason is the last failure that the installer printed, if the run failed.
	Reason string
	// Unchanged is true if the installer changed nothing.
	Unchanged bool
}

// ToRunResult returns what the records keep of the result.
func (result Result) ToRunResult() store.RunResult {
	message := result.Message
	if result.Reason != "" {
		message += ": " + result.Reason
	}
	return store.RunResult{
		Status:       result.Status,
		Message:      message,
		Outputs:      result.Outputs,
		LostOutputs:  result.LostOutputs,
		NeverStarted: result.NeverStarted,
	}
}

// cleanedError is an error whose text has no secret of the run.
type cleanedError struct {
	text string
	err  error
}

func (e cleanedError) Error() string { return e.text }

func (e cleanedError) Unwrap() error { return e.err }

func (r Runner) cleanError(err error) error {
	return cleanedError{
		text: r.Events.CleanText(err.Error()),
		err:  err,
	}
}
