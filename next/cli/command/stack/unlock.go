package stack

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/completion"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

type unlockOptions struct {
	stack   command.StackOptions
	records string
	lockID  string
}

func newUnlockCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts unlockOptions

	cmd := &cobra.Command{
		Use:   "unlock (STACK | -f FILE) ID",
		Short: "Remove the lock that a killed nemo left on records in a bucket",
		Long: `Remove the lock that a killed nemo left on the records of a stack. Only records in a bucket need it:
in a folder, a lock ends with its nemo. The error of the command that finds the lock gives its ID.
First check that the nemo that took the lock does not run any more.`,
		Example: `  nemo stack unlock shop 01JG3Q5T9W
  nemo stack unlock -f shop.yaml 01JG3Q5T9W`,
		Args: command.RequiresRangeArgs(1, 2),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
			if opts.stack.File != "" {
				return nil, cobra.ShellCompDirectiveNoFileComp // the only argument is the ID of the lock
			}
			return completion.StackNames(nemoCli)(cmd, args, toComplete)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			// The arguments are the name of the stack and the ID of the lock.
			// With -f, there is only the ID.
			expectedArgCount := 2
			if opts.stack.File != "" {
				expectedArgCount = 1
			}
			if len(args) != expectedArgCount {
				return errdefs.Errorf(errdefs.ErrInvalid, "expected the ID of the lock, with either the name of the stack or -f FILE")
			}
			if opts.stack.File == "" {
				opts.stack.Name = args[0]
			}
			opts.lockID = args[len(args)-1]
			return runUnlock(cmd.Context(), nemoCli, opts)
		},
	}

	flags := cmd.Flags()
	flags.StringVarP(&opts.stack.File, "file", "f", "", "the manifest of the stack, a YAML `FILE`, if the stack is not saved")
	flags.StringVar(&opts.records, "records", "", "the `LOCATION` of the records, s3://BUCKET/PREFIX, if no saved manifest gives it; for a stack deployed with Terraform, the value of records in its nemo_stack resource")
	cmd.MarkFlagsMutuallyExclusive("file", "records")
	return cmd
}

func runUnlock(ctx context.Context, nemoCli *command.NemoCli, opts unlockOptions) error {
	stack, err := nemoCli.GetStack(opts.stack)
	if err != nil {
		return err
	}
	if opts.records != "" {
		stack = engine.Stack{Manifest: &manifest.Manifest{
			Name:    opts.stack.Name,
			Records: opts.records,
		}}
	}
	nemoEngine, err := nemoCli.NewEngine()
	if err != nil {
		return err
	}
	err = nemoEngine.Unlock(ctx, stack, opts.lockID)
	if errors.Is(err, errdefs.ErrNotFound) && stack.Manifest == nil {
		return fmt.Errorf("%w\n  If the records are in a bucket, give the manifest of the stack: nemo stack unlock -f FILE %s", err, opts.lockID)
	}
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(nemoCli.Err(), "The stack is unlocked")
	return nil
}
