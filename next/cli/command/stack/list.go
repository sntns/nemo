package stack

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/pkg/engine"
)

func newListCommand(nemoCli *command.NemoCli) *cobra.Command {
	var output command.OutputOptions

	cmd := &cobra.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   "List the saved stacks, and the stacks that were run from a file",
		Long: `List the stacks, with one line for each target of a stack. A stack is saved by nemo stack import,
or by nemo installation install when it creates the stack. A stack that was run with -f FILE is not
saved: it is listed if its records are in NEMO_HOME (by default ~/.nemo).`,
		Args: command.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			err := runList(cmd.Context(), nemoCli, output)
			return output.HandleError(nemoCli, err)
		},
	}

	output.AddFormatFlag(cmd.Flags())
	return cmd
}

// stackSummary is a stack on one target.
type stackSummary struct {
	Name    string `json:"name"`
	Current bool   `json:"current,omitempty"`
	// Saved is false for a stack that was run from a file.
	Saved   bool              `json:"saved"`
	Records *engine.StackInfo `json:"records,omitempty"`
}

func runList(ctx context.Context, nemoCli *command.NemoCli, output command.OutputOptions) error {
	nemoEngine, err := nemoCli.NewEngine()
	if err != nil {
		return err
	}
	recordedStacks, err := nemoEngine.ListStacks(ctx)
	if err != nil {
		return err
	}
	savedStackNames, err := nemoCli.ManifestStore().List()
	if err != nil {
		return err
	}
	currentStackName, err := nemoCli.ManifestStore().GetCurrent()
	if err != nil {
		return err
	}

	stackSummaries := []stackSummary{}
	recordedStackNames := []string{}
	for _, recordedStack := range recordedStacks {
		isSaved := slices.Contains(savedStackNames, recordedStack.Name)
		stackSummaries = append(stackSummaries, stackSummary{
			Name:    recordedStack.Name,
			Current: isSaved && recordedStack.Name == currentStackName,
			Saved:   isSaved,
			Records: &recordedStack,
		})
		recordedStackNames = append(recordedStackNames, recordedStack.Name)
	}
	for _, savedStackName := range savedStackNames {
		if slices.Contains(recordedStackNames, savedStackName) {
			continue
		}
		stackSummaries = append(stackSummaries, stackSummary{
			Name:    savedStackName,
			Current: savedStackName == currentStackName,
			Saved:   true,
		})
	}
	slices.SortStableFunc(stackSummaries, func(a, b stackSummary) int {
		return cmp.Compare(a.Name, b.Name)
	})

	rows := [][]string{
		{"NAME", "MANIFEST", "TARGET", "INSTALLATIONS", "LAST OPERATION"},
	}
	for _, summary := range stackSummaries {
		manifestSource := "not saved"
		if summary.Saved {
			manifestSource = "saved"
		}
		if summary.Current {
			manifestSource += " (current)"
		}
		target := command.EmptyCell
		installations := command.EmptyCell
		lastOperation := command.EmptyCell
		if summary.Records != nil {
			target = command.FormatTarget(summary.Records.Target)
			if summary.Records.Error != "" {
				lastOperation = "unreadable records: " + summary.Records.Error
			} else {
				installations = strconv.Itoa(summary.Records.Installations)
				lastOperation = strings.TrimSpace(summary.Records.LastOperation.Name + " " + command.FormatRunStatus(summary.Records.LastOperation.Status))
			}
		}
		rows = append(rows, []string{summary.Name, manifestSource, target, installations, lastOperation})
	}
	return output.PrintResult(nemoCli, stackSummaries, command.FormatTable(rows))
}
