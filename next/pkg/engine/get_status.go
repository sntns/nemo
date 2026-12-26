package engine

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/status"
)

// maxPrintedLines is how many of the last lines of a bundle its status shows.
const maxPrintedLines = 20

// StateNotReady is the state of an installation that has a service that is not ready. The
// other states are those of pkg/status.
const StateNotReady status.State = "Not ready"

// StatusOptions are the options of GetStatus.
type StatusOptions struct {
	// Events receives the events of this call. If it is nil, they go to the sink of the
	// engine.
	Events        event.Sink
	Installations []string
}

// StatusReport is the status of a stack.
type StatusReport struct {
	Stack         string               `json:"stack"`
	Records       RecordsInfo          `json:"records"`
	Installations []InstallationStatus `json:"installations"`
	// Services are the services that the target has for the stack, whoever installed
	// them.
	Services []orchestrator.Service `json:"services"`
	Note     string                 `json:"note,omitempty"`
}

// InstallationStatus is the status of an installation, from the records and from its
// bundle.
type InstallationStatus struct {
	Name      string            `json:"name"`
	Installed bool              `json:"installed"`
	Bundle    records.BundleRef `json:"bundle"`
	LastRun   records.Run       `json:"lastRun"`
	// State is Ready or StateNotReady for an installation whose services nemo sees. For
	// another one, it is the state that its status action gives. It is empty if there is
	// neither. It says nothing of LastRun: after an upgrade that failed, the services of the
	// previous version may be ready.
	State status.State `json:"state,omitempty"`
	// ReadyServices is how many of the services are ready, and ServiceCount how many the
	// installation must have.
	ReadyServices int `json:"readyServices"`
	ServiceCount  int `json:"serviceCount"`
	// Status is the answer of the status action of a bundle that nemo did not build,
	// because nemo does not see its services. It is nil if the bundle has no such action.
	Status *status.Result `json:"status,omitempty"`
}

// GetStatus returns the installations of the records and the services of the target.
// For a bundle that nemo did not build, it also runs the status action, if the bundle
// has one. It takes no lock and changes nothing.
func (e *Engine) GetStatus(ctx context.Context, stack Stack, options StatusOptions) (_ *StatusReport, err error) {
	defer sanitizeError(&err)
	if err := validateInstallationNames(options.Installations); err != nil {
		return nil, err
	}

	// Open the stack. The lines that the bundles print go to the caller, and are kept for
	// the report.
	callEvents := options.Events
	if callEvents == nil {
		callEvents = e.events
	}
	printedLines := &printedLinesSink{
		callEvents: callEvents,
		logTail:    event.LogTail{MaxLines: maxPrintedLines},
	}
	session, err := e.openSession(stack, "status", printedLines, manifest.CallerInputs{})
	if err != nil {
		return nil, err
	}
	defer func() { session.close(err) }()
	stackRecords, err := session.recordsStore.Load(ctx)
	if err != nil {
		return nil, err
	}

	// Connect the target, if something needs it, and select its part of the records
	subject, mustConnect := session.mustConnectTarget(plan.Request{}, stackRecords, load.ManifestBundles{})
	if len(stackRecords.ListPresentVersions()) == 0 && session.orchestrator != nil {
		// Nothing is recorded as installed: only the target can tell if the stack is there.
		subject = stack.Manifest.Name
		mustConnect = true
	}
	var connection targetConnection
	var services []orchestrator.Service
	if mustConnect {
		connection, err = session.connectTarget(ctx, subject)
		if err != nil {
			return nil, err
		}
		services, err = connection.listServices(ctx)
		if err != nil {
			return nil, err
		}
	}
	// SelectTarget does nothing without records, or if targetID is empty.
	stackRecords.SelectTarget(connection.targetID)

	report := &StatusReport{
		Stack:         stack.Manifest.Name,
		Records:       session.recordsInfo,
		Installations: []InstallationStatus{},
		Services:      []orchestrator.Service{},
	}
	if stackRecords == nil {
		for _, service := range services {
			if isInstallationRequested(options.Installations, service.Installation) {
				report.Services = append(report.Services, service)
			}
		}
		report.Note = fmt.Sprintf("no records found for stack %s: they may be in another location: the folder NEMO_HOME (by default ~/.nemo) of another user or computer, a Terraform state, or the location that a manifest gives in records", stack.Manifest.Name)
		return sanitizeValue(report), nil
	}
	for _, installationName := range options.Installations {
		if stackRecords.Installations[installationName] == nil {
			return nil, errdefs.Errorf(errdefs.ErrNotFound, "installation %s not found in the records of stack %s", installationName, stack.Manifest.Name)
		}
	}
	var notes []string

	// Services
	var unreadBundles errdefs.Diagnostics
	if connection.serviceReader != nil {
		services, unreadBundles = session.addExpectedServices(stackRecords, services)
	}
	for _, unreadBundle := range unreadBundles {
		if isInstallationRequested(options.Installations, unreadBundle.Subject) {
			notes = append(notes, unreadBundle.Error()+", so its missing services are not listed")
		}
	}
	var unrecordedServices []orchestrator.Service
	for _, service := range services {
		if !isInstallationRequested(options.Installations, service.Installation) {
			continue
		}
		report.Services = append(report.Services, service)
		if !stackRecords.Installations[service.Installation].IsPresent() {
			unrecordedServices = append(unrecordedServices, service)
		}
	}

	// Installations
	for _, installationName := range slices.Sorted(maps.Keys(stackRecords.Installations)) {
		if !isInstallationRequested(options.Installations, installationName) {
			continue
		}
		installation := stackRecords.Installations[installationName]
		serviceCount := 0
		readyServices := 0
		for _, service := range report.Services {
			if service.Installation != installationName {
				continue
			}
			serviceCount++
			if service.IsReady() {
				readyServices++
			}
		}
		var state status.State
		if serviceCount > 0 {
			state = StateNotReady
		}
		if serviceCount > 0 && readyServices == serviceCount {
			state = status.Ready
		}
		report.Installations = append(report.Installations, InstallationStatus{
			Name:          installationName,
			Installed:     installation.Installed,
			Bundle:        installation.Bundle,
			LastRun:       installation.LastRun(),
			State:         state,
			ReadyServices: readyServices,
			ServiceCount:  serviceCount,
		})
		if installation.PendingRun != nil {
			notes = append(notes, fmt.Sprintf("%s: the last %s has no result yet: it is still running, or nemo was killed and the next up will read the result", installationName, installation.PendingRun.Action))
		}
	}

	// Notes
	if len(unrecordedServices) > 0 {
		notes = append(notes, "services are running for installations that are not in the records: "+strings.Join(listServiceInstallations(unrecordedServices), ", "))
	}
	installationsByOtherTarget := stackRecords.ListInstallationsByOtherTarget()
	if len(installationsByOtherTarget) > 0 && len(stackRecords.ListPresentVersions()) == 0 {
		otherTargets := slices.Sorted(maps.Keys(installationsByOtherTarget))
		notes = append(notes, fmt.Sprintf("%s is not installed on this target, %s, but on %s", stack.Manifest.Name, connection.targetID, strings.Join(otherTargets, " and on ")))
	}
	report.Note = strings.Join(notes, "\n")

	// Run the status action of the bundles that nemo did not build
	bundlesWithStatusAction := map[string]load.RenderedBundle{}
	for _, installationStatus := range report.Installations {
		installation := stackRecords.Installations[installationStatus.Name]
		if !installation.IsPresent() || installation.PendingRun != nil {
			continue // its installer may be running
		}
		bundle, err := load.LoadRecordedBundle(stackRecords, installation.Bundle)
		if err != nil {
			continue // its status action cannot be read
		}
		if !bundle.IsBuiltByNemo() && bundle.FindStatusAction() != "" {
			bundlesWithStatusAction[installationStatus.Name] = load.RenderedBundle{Bundle: bundle}
		}
	}
	if len(bundlesWithStatusAction) == 0 {
		return sanitizeValue(report), nil
	}
	statusesByInstallation := map[string]status.Result{}
	driverError := session.openDriver()
	if driverError != nil {
		for installationName := range bundlesWithStatusAction {
			statusesByInstallation[installationName] = status.NewUnknownResult(driverError.Error())
		}
	} else {
		statusReader := session.newStatusReader(connection)
		statusReader.ReadPrintedLines = func(nodeID string) []string {
			return printedLines.listLines(stack.Manifest.Name, nodeID)
		}
		statusesByInstallation, err = statusReader.ReadStatuses(ctx, stackRecords, slices.Sorted(maps.Keys(bundlesWithStatusAction)), bundlesWithStatusAction)
		if err != nil {
			return sanitizeValue(report), err
		}
	}
	for i, installationStatus := range report.Installations {
		bundleStatus, hasStatus := statusesByInstallation[installationStatus.Name]
		if hasStatus {
			report.Installations[i].Status = &bundleStatus
			report.Installations[i].State = bundleStatus.State
		}
	}
	return sanitizeValue(report), nil
}

// isInstallationRequested returns true if a command that names these installations, or
// none for all of them, is about this one.
func isInstallationRequested(requestedInstallations []string, installationName string) bool {
	return len(requestedInstallations) == 0 || slices.Contains(requestedInstallations, installationName)
}
