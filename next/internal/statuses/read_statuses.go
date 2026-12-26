// Package statuses reads the statuses of installations, with the action of their
// bundles that gives it.
package statuses

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/operation"
	"github.com/sntns/nemo/next/internal/runner"
	"github.com/sntns/nemo/next/internal/sanitize"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/status"
)

// statusDeadline is how long a bundle has to give its status.
const statusDeadline = time.Minute

// Reader reads the statuses of the installations of a stack on one target.
type Reader struct {
	InputResolver    inputs.Resolver
	OperationBuilder operation.Builder
	Runner           runner.Runner
	Events           *bus.Bus
	// ReadPrintedLines returns the lines that a node printed, for a bundle that
	// prints its status and writes no output. If it is nil, these lines are not in
	// the status.
	ReadPrintedLines func(nodeID string) []string
}

// ReadStatuses reads the statuses of these installations, all at once. The status of
// an installation that cannot answer is Unknown, with the reason. The only error is
// the end of ctx.
func (r Reader) ReadStatuses(ctx context.Context, stackRecords *records.StackRecords, installationNames []string, bundles map[string]load.RenderedBundle) (map[string]status.Result, error) {
	statusesByInstallation := map[string]status.Result{}
	var mutex sync.Mutex
	group, ctx := errgroup.WithContext(ctx)
	for _, installationName := range installationNames {
		group.Go(func() error {
			releaseSlot, err := r.Runner.AcquireSlot(ctx)
			if err != nil {
				return err
			}
			defer releaseSlot()

			statusEvent := event.Event{
				NodeID: operation.EventNodeID(installationName, status.Action),
				Action: event.ActionStatus,
			}
			return event.RunStep(r.Events, statusEvent, func() error {
				installationStatus := r.readStatus(ctx, stackRecords, installationName, bundles[installationName])
				mutex.Lock()
				defer mutex.Unlock()
				statusesByInstallation[installationName] = installationStatus
				return ctx.Err()
			})
		})
	}
	return statusesByInstallation, group.Wait()
}

// readStatus runs the status action of an installation and parses what it wrote.
func (r Reader) readStatus(ctx context.Context, stackRecords *records.StackRecords, installationName string, bundle load.RenderedBundle) status.Result {
	// The bus knows the secrets of the action once BuildCustomOperation has registered its
	// run. The errors of the Runner are cleaned already.
	installation, err := r.InputResolver.RestoreInstallation(stackRecords, installationName, bundle)
	if err != nil {
		return status.NewUnknownResult(sanitize.Text(err.Error()))
	}
	action := bundle.FindStatusAction()
	statusOperation, err := r.OperationBuilder.BuildCustomOperation(ctx, r.InputResolver, stackRecords, installation, action)
	if err != nil {
		return status.NewUnknownResult(r.Events.CleanText(err.Error()))
	}
	statusOperation.Deadline = statusDeadline
	statusRunner := r.Runner
	statusRunner.DeadlineSetting = "" // the deadline is not that of the manifest

	installerResult, err := statusRunner.Run(ctx, statusOperation, bundle.IsBuiltByNemo(), nil)
	if err != nil {
		return status.NewUnknownResult(action + " failed: " + err.Error())
	}
	defer r.Runner.RemoveRunObject(ctx, statusOperation.RunReference)
	if installerResult.NeverStarted {
		return status.NewUnknownResult(action + ": " + installerResult.Message)
	}
	if installerResult.Status != records.Succeeded {
		return status.NewUnknownResult(fmt.Sprintf("%s %s: %s", action, installerResult.Status, installerResult.ToRunResult().Message))
	}

	statusOutput := installerResult.Outputs[status.Output]
	report, err := status.Parse(statusOutput)
	if err != nil && r.ReadPrintedLines == nil {
		return status.NewUnknownResult(r.Events.CleanText(err.Error()))
	}
	if err != nil {
		printedLines := r.ReadPrintedLines(operation.EventNodeID(installationName, action))
		printedLines = append(printedLines, r.Events.CleanText(string(statusOutput)))
		printedText := strings.TrimSpace(strings.Join(printedLines, "\n"))
		if printedText == "" {
			return status.NewUnknownResult(action + " wrote no status and printed nothing")
		}
		return status.Result{State: status.Unknown, PrintedText: printedText}
	}
	return status.NewResult(sanitize.Value(report, r.Events.CleanText))
}
