package stack

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/cli/command/formatter"
	"github.com/sntns/nemo/pkg/nemo"
)

// logColors tell the services apart in the logs, as Compose does.
var logColors = []string{"6", "3", "2", "5", "4", "14", "11", "10", "13", "12"}

// NewLogsCommand returns the command that prints the logs of a stack.
func NewLogsCommand(nemoCli command.Cli) *cobra.Command {
	var request nemo.LogsRequest
	cmd := &cobra.Command{
		Use:   "logs [INSTALLATION [SERVICE]]",
		Short: "Print the logs of the services of a stack, of one installation, or of one service",
		Example: `  nemo logs -f
  nemo logs api --tail 100
  nemo logs database postgres -f`,
		Args:              cobra.MaximumNArgs(2),
		ValidArgsFunction: completion.Services(nemoCli),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				request.Installation = args[0]
			}
			if len(args) > 1 {
				request.Service = args[1]
			}
			return runLogs(cmd.Context(), nemoCli, request)
		},
	}
	cmd.Flags().BoolVarP(&request.Follow, "follow", "f", false, "follow the logs, until interrupted")
	cmd.Flags().StringVarP(&request.Tail, "tail", "n", "all", "how many lines of each service to start with: a number, or all")
	return cmd
}

func runLogs(ctx context.Context, nemoCli command.Cli, request nemo.LogsRequest) error {
	var err error
	if request.Stack, err = nemoCli.StackName(""); err != nil {
		return err
	}
	api, err := nemoCli.API(nemo.Options{})
	if err != nil {
		return err
	}
	// The services are read first, to give each its color and to line up the logs.
	current, err := api.Status(ctx, request.Stack)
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
	output := nemoCli.Out()
	request.Line = func(service, line string) {
		mutex.Lock()
		defer mutex.Unlock()
		_, _ = formatter.Fprintln(output, cmp.Or(prefixes[service], service+" |"), line)
	}
	return api.Logs(ctx, request)
}
