// Package driver defines how nemo runs an installer. The driver docker runs it
// as a container on the target, and the driver kubernetes runs it as a Job of a
// cluster. A driver runs one action of any CNAB bundle, and returns its outputs
// and how it ended. It knows nothing about plans, records or manifests.
//
// The container or the Job of a run is called its run object. nemo may be
// killed at any moment. The next nemo finds the run object by its labels, and
// continues the work of the first one. The name of the run object prevents two
// runs that modify the same installation.
//
// A new feature of the drivers is a new optional interface, which nemo finds
// with a type assertion, as database/sql/driver does. A new method in Driver
// would break every driver written outside nemo.
package driver

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// ErrStopTimeout is the error of Stop and Remove when the installer has not ended in
// the time that its driver gives it to stop. Its text is also recorded as the result
// of the run.
var ErrStopTimeout = errors.New("the installer did not end in time, and may still be running")

// Factories has the drivers that nemo knows, by name.
type Factories = plugin.Factories[Driver]

// Driver runs installers. Every method finds a run by its RunReference only,
// even if another process started it. The methods may be called at the same time.
type Driver interface {
	// Capabilities returns what is true of every run of this driver. nemo may
	// call it before the driver has connected.
	Capabilities() Capabilities

	// Start creates the run object, and returns once the target has all it needs
	// to run the installer.
	//
	// If it returns an error, the installer has not run, and will not run once
	// Remove has been called. If it returns no error, the installer may run,
	// and Wait tells whether it did. The error is errdefs.ErrAlreadyExists if
	// another run object has the same name.
	Start(ctx context.Context, operation Operation) error

	// Logs reads what the installer prints, from its first byte, during the run
	// and after it. The reading ends when the installer does. If ctx ends first,
	// the reading ends with an error.
	//
	// The error is errdefs.ErrNotFound if, and only if, the target answered and
	// has no run object of that run.
	Logs(ctx context.Context, runReference RunReference) (io.ReadCloser, error)

	// Wait returns when the installer has ended, or at once if it had already
	// ended. It reads the outputs. outputPaths has the path of each output by
	// its name. The failure of the installer is in the Exit, and is not an
	// error of Wait. When ctx ends, Wait returns but the installer keeps
	// running.
	//
	// The error is errdefs.ErrNotFound if, and only if, the target answered and
	// has no run object of that run.
	Wait(ctx context.Context, runReference RunReference, outputPaths map[string]string) (Exit, error)

	// Stop asks the installer to stop, kills it if it does not, and returns
	// when it has ended. It returns false and no error if the installer was not
	// running, or if there is no run object.
	//
	// Each driver decides how long it waits for the installer to end:
	//   - docker waits without a limit. Docker itself kills the installer after
	//     its grace period, so the wait ends.
	//   - kubernetes waits for the grace period of its settings and a few seconds
	//     more, because the node of the installer may be dead. If the cluster
	//     answers and the installer has not ended by then, the error is
	//     ErrStopTimeout.
	//
	// It is another error if ctx ends, or if the target does not answer.
	//
	// A Wait that began before Stop reads the outputs that the installer writes
	// while it stops. A Wait that begins after Stop may not find them any more.
	Stop(ctx context.Context, runReference RunReference) (bool, error)

	// List returns the run objects of a stack on one target, whichever nemo
	// created them. The zero Identity selects the runs that need no target. It
	// does not select the runs of all the targets.
	List(ctx context.Context, stackName string, targetIdentity target.Identity) ([]RunObject, error)

	// Remove stops the installer if it runs, removes the run object, and
	// returns when both are done. It does nothing if there is no run object. It
	// waits as long as Stop does, and may return ErrStopTimeout too.
	//
	// nemo calls it only after it has recorded how the run ended, because the
	// run object is the only other place that has it.
	Remove(ctx context.Context, runReference RunReference) error

	// Close closes the connection to the target. The installers keep running.
	Close() error
}

// Capabilities is what is true of every run of a driver.
type Capabilities struct {
	// RunsOutsideTarget is true if the installers do not run on the Docker of
	// the target. nemo then connects to that Docker only for a bundle that
	// deploys on it.
	RunsOutsideTarget bool
}

// RunReference identifies a run object. The labels of the run object have it. The
// label of the target is a hash.
type RunReference struct {
	Stack        string
	Installation string
	RunID        string
	// Target is the target that the run acts on. One namespace of a cluster may
	// have the run objects of several targets.
	Target target.Identity
}

// State is the state of a run object.
type State string

const (
	// StateRunning is the state of an installer that runs, or that is going to
	// run.
	StateRunning State = "running"
	// StateExited is the state of an installer that has ended, or that will
	// never run because its nemo was killed before the start.
	StateExited State = "exited"
)

// RunObject is a run object found on the target.
type RunObject struct {
	RunReference
	// Action, Modifies and PreviousRunID are those of the Operation given to
	// Start.
	Action        string
	Modifies      bool
	PreviousRunID string
	State         State
	// Name is the name of the object on the target.
	Name string
	// StopCommand is the command that the user can type to stop the installer.
	StopCommand string
	// CreatedAt and EndedAt are times of the clock of the target. EndedAt is zero
	// while the installer runs, and if it never ran.
	CreatedAt time.Time
	EndedAt   time.Time
}

// Exit is how a run ended.
type Exit struct {
	// Code is the installer's exit code, or -1 when the target does not know it.
	Code int
	// Message tells the user how the run ended. A failure always has a message.
	// The message has the exit code if the target knows it.
	Message string
	// Outputs has the outputs that the installer wrote, by name, even if it
	// failed.
	Outputs map[string][]byte
	// LostOutputs has the names of the outputs that the installer may have
	// written and that the driver cannot read. An output that the installer did
	// not write is not in it, and not in Outputs either.
	LostOutputs []string
	// NeverStarted is true if the installer has not run and will not run. What is
	// installed has not changed.
	NeverStarted bool
}
