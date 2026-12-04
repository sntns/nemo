package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/cli/command/formatter"
	"github.com/sntns/nemo/pkg/cnab"
	"github.com/sntns/nemo/pkg/nemo"
	"github.com/sntns/nemo/pkg/storage"
)

func status(nemoCli command.Cli) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:     "status",
		Short:   "Show where a stack stands: its installations, and the services they run",
		Example: "  nemo status                   # the current stack\n  nemo status --stack demo --all",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, arguments []string) error {
			stack, err := nemoCli.StackName("")
			if err != nil {
				return err
			}
			api, err := nemoCli.API(nemo.Options{})
			if err != nil {
				return err
			}
			current, err := api.Status(cmd.Context(), stack)
			if err != nil {
				return err
			}
			if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
				return formatter.Render(cmd, current, nil)
			}
			_, err = lipgloss.Fprint(cmd.OutOrStdout(), statusText(current, all, time.Now()))
			return err
		},
	}
	cmd.Flags().BoolVarP(&all, "all", "a", false, "show the services of every installation, not only of those not ready")
	cmd.Flags().Bool("json", false, "print the status as JSON on stdout")
	return cmd
}

// statusText is a line for each installation, its services below when it
// is not ready, or with all, every line's columns lined up.
func statusText(current nemo.StackStatus, all bool, now time.Time) string {
	var text strings.Builder
	title := []string{current.Target.Orchestrator}
	if where := cmp.Or(current.Target.Host, current.Target.Context); where != "" {
		title = append(title, where)
	}
	fmt.Fprintf(&text, "%s%s\n\n", formatter.Bold.Render(current.Name), formatter.Faint.Render(" · "+strings.Join(title, " · ")))

	var rows []row
	for _, installation := range current.Installations {
		ready := 0
		for _, service := range installation.Services {
			if serviceReady(service) {
				ready++
			}
		}
		count := ""
		if len(installation.Services) > 0 {
			count = fmt.Sprintf("%d/%d services", ready, len(installation.Services))
		}
		line := row{cells: [4]string{installation.Name, installation.Version, formatter.LastAction(installation.Action, installation.Result) + " " + formatter.Ago(installation.Modified, now), count}}
		unfold := true
		switch {
		case installation.Result == cnab.StatusFailed || installation.Result == cnab.StatusCanceled:
			line.icon, line.styles = formatter.Red.Render("✖"), [4]lipgloss.Style{formatter.Bold, formatter.Plain, formatter.Red, formatter.Plain}
		case !installation.Installed:
			line.icon, line.styles, unfold = formatter.Faint.Render("·"), [4]lipgloss.Style{formatter.Faint, formatter.Faint, formatter.Faint, formatter.Faint}, false
		case installation.Result != cnab.StatusSucceeded || ready < len(installation.Services):
			line.icon, line.styles = formatter.Yellow.Render("◌"), [4]lipgloss.Style{formatter.Bold, formatter.Plain, formatter.Yellow, formatter.Yellow}
		default:
			line.icon, line.styles, unfold = formatter.Green.Render("✔"), [4]lipgloss.Style{formatter.Plain, formatter.Faint, formatter.Faint, formatter.Faint}, all
		}
		rows = append(rows, line)
		if unfold {
			for _, service := range installation.Services {
				rows = append(rows, serviceRow(service))
			}
		}
	}
	writeRows(&text, rows)
	if len(current.Objects) > 0 {
		var objects []row
		for _, object := range current.Objects {
			objects = append(objects, objectRow(object))
		}
		text.WriteString("\n")
		writeRows(&text, objects)
	}
	return text.String()
}

// writeRows writes the rows, their columns lined up.
func writeRows(text *strings.Builder, rows []row) {
	var widths [4]int
	for _, line := range rows {
		for i, cell := range line.cells {
			if i == 0 {
				cell = strings.Repeat(" ", line.indent) + cell
			}
			widths[i] = max(widths[i], len(cell))
		}
	}
	for _, line := range rows {
		last := 0
		for i, cell := range line.cells {
			if cell != "" {
				last = i
			}
		}
		text.WriteString(strings.Repeat(" ", line.indent) + line.icon + " ")
		for i := 0; i <= last; i++ {
			cell, width := line.cells[i], widths[i]
			if i == 0 {
				width -= line.indent
			}
			if i < last {
				cell = fmt.Sprintf("%-*s  ", width, cell)
			}
			text.WriteString(line.styles[i].Render(cell))
		}
		text.WriteString("\n")
	}
}

// row is a line of the status: an installation, or one of its services
// below it, with its name, version, state and count of what runs.
type row struct {
	indent int
	icon   string
	cells  [4]string
	styles [4]lipgloss.Style
}

// objectRow is the line of an object the installations declare, after
// theirs: its kind and name, and those that use it, one or several alike.
func objectRow(object storage.ObjectUse) row {
	users := ""
	switch len(object.Users) {
	case 0:
	case 1:
		users = "used by " + object.Users[0]
	default:
		users = fmt.Sprintf("used by %d installations", len(object.Users))
	}
	return row{icon: formatter.Faint.Render("▪"), cells: [4]string{object.Kind + " " + object.Name, users}, styles: [4]lipgloss.Style{formatter.Plain, formatter.Faint}}
}

// serviceRow is the line of a service: green once ready, red when its
// containers stopped or are unhealthy, yellow on their way; its state is
// said only when it is not ready.
func serviceRow(service nemo.ServiceState) row {
	icon, style, state, count := "◌", formatter.Yellow, service.State, formatter.Yellow
	switch {
	case serviceReady(service):
		icon, style, state, count = "✔", formatter.Green, "", formatter.Faint
	case slices.Contains([]string{"exited", "dead", "unhealthy"}, service.State):
		icon, style, count = "✖", formatter.Red, formatter.Red
	}
	return row{
		indent: 2,
		icon:   style.Render(icon),
		cells:  [4]string{service.Name, "", state, fmt.Sprintf("%d/%d", service.Running, service.Desired)},
		styles: [4]lipgloss.Style{formatter.Plain, formatter.Plain, style, count},
	}
}

// serviceReady reports whether all the tasks or containers of the service run.
func serviceReady(service nemo.ServiceState) bool {
	return service.Running >= service.Desired && (service.State == "running" || service.State == "healthy")
}

// logColors tell the services apart in the logs, as Compose does.
var logColors = []string{"6", "3", "2", "5", "4", "14", "11", "10", "13", "12"}

func logs(nemoCli command.Cli) *cobra.Command {
	request := nemo.LogsRequest{}
	cmd := &cobra.Command{
		Use:   "logs [INSTALLATION [SERVICE]]",
		Short: "Print the logs of the services of a stack, of one installation, or of one service",
		Example: `  nemo logs -f
  nemo logs api --tail 100
  nemo logs database postgres -f`,
		Args:              cobra.MaximumNArgs(2),
		ValidArgsFunction: completion.Services(nemoCli),
		RunE: func(cmd *cobra.Command, arguments []string) error {
			var err error
			if request.Stack, err = nemoCli.StackName(""); err != nil {
				return err
			}
			if len(arguments) > 0 {
				request.Installation = arguments[0]
			}
			if len(arguments) > 1 {
				request.Service = arguments[1]
			}
			api, err := nemoCli.API(nemo.Options{})
			if err != nil {
				return err
			}
			// The services are read first, to give each its color and to line up the logs.
			current, err := api.Status(cmd.Context(), request.Stack)
			if err != nil {
				return err
			}
			prefixes := map[string]string{}
			width := 0
			for _, installation := range current.Installations {
				for _, service := range installation.Services {
					if cmp.Or(request.Installation, installation.Name) == installation.Name && cmp.Or(request.Service, service.Name) == service.Name {
						width = max(width, len(service.Name))
						prefixes[service.Name] = ""
					}
				}
			}
			for i, service := range slices.Sorted(maps.Keys(prefixes)) {
				style := lipgloss.NewStyle().Foreground(lipgloss.Color(logColors[i%len(logColors)]))
				prefixes[service] = style.Render(fmt.Sprintf("%-*s |", width, service))
			}
			var mutex sync.Mutex
			output := cmd.OutOrStdout()
			request.Line = func(service, line string) {
				mutex.Lock()
				defer mutex.Unlock()
				_, _ = lipgloss.Fprintln(output, cmp.Or(prefixes[service], service+" |"), line)
			}
			return api.Logs(cmd.Context(), request)
		},
	}
	cmd.Flags().BoolVarP(&request.Follow, "follow", "f", false, "follow the logs, until interrupted")
	cmd.Flags().StringVarP(&request.Tail, "tail", "n", "all", "how many lines of each service to start with: a number, or all")
	return cmd
}
