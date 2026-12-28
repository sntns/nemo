package stack

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/formatter"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/status"
)

// formatStatus returns the tables of the installations and of the services, the
// status that each bundle gives, then a sentence that says whether the stack is
// ready.
func formatStatus(report *engine.StatusReport, opts statusOptions) string {
	sections := []string{}
	if table := formatInstallations(report, opts); table != "" {
		sections = append(sections, table)
	}
	if table := formatServices(report, opts); table != "" {
		sections = append(sections, table)
	}
	if bundleStatuses := formatBundleStatuses(report); bundleStatuses != "" {
		sections = append(sections, bundleStatuses)
	}
	if summary := formatSummary(report, opts); summary != "" {
		sections = append(sections, summary+"\n")
	}
	if report.Note != "" {
		sections = append(sections, report.Note+"\n")
	}
	return strings.Join(sections, "\n")
}

func formatInstallations(report *engine.StatusReport, opts statusOptions) string {
	rows := [][]string{
		{"INSTALLATION", "VERSION", "LAST RUN", "WHEN", "SERVICES", "STATE"},
	}
	recordedInstallations := []string{}
	for _, installation := range report.Installations {
		recordedInstallations = append(recordedInstallations, installation.Name)
		if isUninstalled(installation) && installation.ServiceCount == 0 && !opts.all && len(opts.installations) == 0 {
			continue
		}
		runTime := installation.LastRun.Ended.Local().Format(time.DateTime)
		if installation.LastRun.Status == records.Running {
			runTime = "since " + installation.LastRun.Created.Local().Format(time.DateTime)
		}
		rows = append(rows, []string{
			installation.Name,
			cmp.Or(installation.Bundle.Version, installation.LastRun.Version),
			installation.LastRun.Action + " " + command.FormatRunStatus(installation.LastRun.Status),
			runTime,
			formatReadyServices(installation.ReadyServices, installation.ServiceCount),
			command.FormatState(installation.State),
		})
	}

	// The services of the target that no recorded installation has
	unrecordedInstallations := []string{}
	serviceCounts := map[string]int{}
	readyServices := map[string]int{}
	for _, service := range report.Services {
		if slices.Contains(recordedInstallations, service.Installation) {
			continue
		}
		if !slices.Contains(unrecordedInstallations, service.Installation) {
			unrecordedInstallations = append(unrecordedInstallations, service.Installation)
		}
		serviceCounts[service.Installation]++
		if service.IsReady() {
			readyServices[service.Installation]++
		}
	}
	for _, installationName := range unrecordedInstallations {
		state := engine.StateNotReady
		if readyServices[installationName] == serviceCounts[installationName] {
			state = status.Ready
		}
		rows = append(rows, []string{
			cmp.Or(installationName, command.EmptyCell),
			command.EmptyCell,
			"not in the records",
			command.EmptyCell,
			formatReadyServices(readyServices[installationName], serviceCounts[installationName]),
			command.FormatState(state),
		})
	}
	if len(rows) == 1 {
		return ""
	}
	return command.FormatTable(rows)
}

func formatServices(report *engine.StatusReport, opts statusOptions) string {
	rows := [][]string{
		{"SERVICE", "INSTALLATION", "STATE", "READY"},
	}
	for _, service := range report.Services {
		if service.IsReady() && !opts.all {
			continue
		}
		serviceState := service.State
		if !service.IsReady() {
			serviceState = formatter.Yellow.Render(serviceState)
		}
		rows = append(rows, []string{
			service.Name,
			cmp.Or(service.Installation, command.EmptyCell),
			serviceState,
			fmt.Sprintf("%d/%d", service.Running, service.Desired),
		})
	}
	if len(rows) == 1 {
		return ""
	}
	return command.FormatTable(rows)
}

func formatBundleStatuses(report *engine.StatusReport) string {
	bundleStatuses := ""
	for _, installation := range report.Installations {
		if installation.Status == nil {
			continue
		}
		var lines []string
		if installation.Status.PrintedText != "" {
			lines = strings.Split(installation.Status.PrintedText, "\n")
		} else if installation.Status.State == status.Unknown {
			lines = []string{installation.Status.String()}
		} else {
			lines = installation.Status.Report.FormatLines()
			// A bundle that is ready and has no message needs no line of its own: the
			// table already shows its state.
			if installation.Status.State == status.Ready && len(lines) == 1 && installation.Status.Report.Message == "" {
				continue
			}
		}
		bundleStatuses += "Status of " + installation.Name + ":\n  " + strings.Join(lines, "\n  ") + "\n"
	}
	return bundleStatuses
}

// formatSummary returns the sentence that says whether the stack is ready, or that nemo
// cannot tell. It is empty when report.Note already says what is wrong.
func formatSummary(report *engine.StatusReport, opts statusOptions) string {
	// What the sentence is about: "shop is", or the installations named on the command
	// line: "api is", "api, web are".
	subject := report.Stack
	verb := "is"
	if len(opts.installations) > 0 {
		subject = strings.Join(opts.installations, ", ")
	}
	if len(opts.installations) > 1 {
		verb = "are"
	}

	// The problems, if there are some
	failedInstallations := []string{}
	notReadyTexts := []string{}
	for _, installation := range report.Installations {
		if installation.LastRun.Status == records.Failed || installation.LastRun.Status == records.Canceled {
			failedInstallations = append(failedInstallations, installation.Name)
		}
		if installation.Status == nil || installation.Status.State == status.Unknown {
			continue
		}
		worstState := installation.Status.Report.WorstState()
		if worstState != status.Ready {
			notReadyTexts = append(notReadyTexts, installation.Name+" reports "+string(worstState))
		}
	}
	unreadyServiceCount := 0
	for _, service := range report.Services {
		if !service.IsReady() {
			unreadyServiceCount++
		}
	}
	problems := []string{}
	if len(failedInstallations) > 0 {
		problems = append(problems, fmt.Sprintf("the last run of %s did not succeed", strings.Join(failedInstallations, ", ")))
	}
	if len(notReadyTexts) > 0 {
		problems = append(problems, strings.Join(notReadyTexts, ", "))
	}
	if unreadyServiceCount == 1 {
		problems = append(problems, fmt.Sprintf("1 of %s is not ready", formatCount(len(report.Services), "service")))
	}
	if unreadyServiceCount > 1 {
		problems = append(problems, fmt.Sprintf("%d of %s are not ready", unreadyServiceCount, formatCount(len(report.Services), "service")))
	}
	if len(failedInstallations) > 0 {
		return fmt.Sprintf("%s %s not ready: %s.\n  To see why, run: nemo installation runs %s%s", subject, verb, strings.Join(problems, "; "), failedInstallations[0], opts.stack.FormatFlags())
	}
	if len(problems) > 0 {
		return fmt.Sprintf("%s %s not ready: %s.", subject, verb, strings.Join(problems, "; "))
	}
	if report.Note != "" {
		return ""
	}

	// No problem: what is installed, and what nemo cannot check
	installedCount := 0
	unknownInstallations := []string{}
	for _, installation := range report.Installations {
		if !isUninstalled(installation) {
			installedCount++
		}
		if installation.Status != nil && installation.Status.State == status.Unknown {
			unknownInstallations = append(unknownInstallations, installation.Name)
		}
	}
	if installedCount == 0 && len(report.Services) == 0 {
		return fmt.Sprintf("%s %s not installed.", subject, verb)
	}
	if len(unknownInstallations) > 0 && len(unknownInstallations) == installedCount {
		return fmt.Sprintf("nemo cannot tell whether %s %s ready: read the status of %s above.", subject, verb, strings.Join(unknownInstallations, ", "))
	}
	counts := []string{}
	if len(opts.installations) == 0 {
		counts = append(counts, formatCount(installedCount, "installation"))
	}
	if len(report.Services) > 0 {
		counts = append(counts, formatCount(len(report.Services), "service")+" ready")
	}
	countsText := ""
	if len(counts) > 0 {
		countsText = ": " + strings.Join(counts, ", ")
	}
	if len(unknownInstallations) > 0 {
		return fmt.Sprintf("No problem found in %s%s. nemo cannot check %s: read the status above.", subject, countsText, strings.Join(unknownInstallations, ", "))
	}
	return fmt.Sprintf("%s %s ready%s.", subject, verb, countsText)
}

func isUninstalled(installation engine.InstallationStatus) bool {
	return !installation.Installed &&
		installation.LastRun.Action == records.ActionUninstall &&
		installation.LastRun.Status == records.Succeeded
}

func formatReadyServices(readyServices, serviceCount int) string {
	if serviceCount == 0 {
		return command.EmptyCell
	}
	return fmt.Sprintf("%d/%d", readyServices, serviceCount)
}

func formatCount(count int, word string) string {
	if count == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", count, word)
}
