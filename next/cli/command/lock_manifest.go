package command

import (
	"context"
	"os"
	"os/user"
	"time"

	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// LockManifest takes the lock of the saved manifest of a stack, for a command that changes
// the manifest or that deploys it. It returns the function that releases the lock. The
// operation is the command, as another nemo that waits for the lock shows it. A command on
// a file given with -f takes no lock, because nemo never writes this file.
func (cli *NemoCli) LockManifest(ctx context.Context, stackName, operation string, lockOptions LockOptions, progressPrinter event.Sink) (unlock func(), err error) {
	currentUser, err := user.Current()
	if err != nil {
		currentUser = &user.User{Username: "unknown"}
	}
	hostName, err := os.Hostname()
	if err != nil {
		hostName = "unknown"
	}
	lockInfo := records.LockInfo{
		ID:        cnab.NewRunID(),
		Operation: operation,
		Who:       currentUser.Username + "@" + hostName,
		PID:       os.Getpid(),
		Version:   "nemo " + cli.version,
		Created:   time.Now(),
	}
	lockEvents := event.SinkFunc(func(lockEvent event.Event) {
		lockEvent.Time = time.Now()
		lockEvent.Stack = stackName
		lockEvent.Operation = operation
		progressPrinter.Emit(lockEvent)
	})
	return cli.ManifestStore().Lock(ctx, stackName, lockInfo, lockOptions.Timeout, lockEvents)
}
