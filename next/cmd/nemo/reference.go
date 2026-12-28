package main

import (
	"github.com/spf13/cobra"
	"github.com/spf13/cobra/doc"
)

// newReferenceCommand returns the hidden command that writes the reference of the
// commands for the documentation, one Markdown page for each.
func newReferenceCommand() *cobra.Command {
	return &cobra.Command{
		Use:    "reference DIRECTORY",
		Short:  "Write the reference of the commands",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rootCommand := cmd.Root()
			rootCommand.DisableAutoGenTag = true
			return doc.GenMarkdownTree(rootCommand, args[0])
		},
	}
}
