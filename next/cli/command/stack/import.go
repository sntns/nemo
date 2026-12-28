package stack

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/progress"
	"github.com/sntns/nemo/next/cli/command/stack/editor"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
)

type importOptions struct {
	file   string
	name   string
	remote string
	// skipsEditor is for --yes.
	skipsEditor bool
	lock        command.LockOptions
}

func newImportCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts importOptions

	cmd := &cobra.Command{
		Use:   "import FILE",
		Short: "Save a manifest, to use its stack by name, and make it the current stack",
		Long: `Save a copy of the manifest FILE in NEMO_HOME (by default ~/.nemo), and make its stack the current
one. The other commands then use this stack without -f, or by its name with --stack NAME. If a
manifest was saved for this stack, the new one replaces it. Nothing is deployed: nemo up does it.

On a terminal, an editor first reads the bundles, shows the stack and what it lacks, and can change
it. With --yes, and in a script, the manifest is saved as it is and nothing is read.`,
		Example: `  nemo stack import shop.yaml
  nemo stack import shop.yaml --yes
  nemo up`,
		Args: command.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.file = args[0]
			return runImport(cmd.Context(), nemoCli, opts)
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&opts.name, "name", "", "the `NAME` of the stack; it overrides name in the manifest")
	flags.StringVar(&opts.remote, "remote", "", "the `ADDRESS` of the bundles that only have a version, such as docker://registry.example.com/shop/{{.Component}}:{{.Version}}; it overrides remote in the manifest")
	flags.BoolVarP(&opts.skipsEditor, "yes", "y", false, "save the manifest as it is, without the editor")
	opts.lock.AddFlags(flags)
	return cmd
}

func runImport(ctx context.Context, nemoCli *command.NemoCli, opts importOptions) error {
	importedManifest, err := manifest.LoadWithoutValidation(opts.file)
	if err != nil {
		return err
	}
	if opts.name != "" {
		importedManifest.Name = opts.name
	}
	if opts.remote != "" {
		// The manifest is saved, then read from another folder.
		importedManifest.Remote = manifest.MakeAddressAbsolute(opts.remote, "")
	}

	opensEditor := !opts.skipsEditor && canOpenEditor(nemoCli)
	if !opensEditor {
		if err := importedManifest.Validate(); err != nil {
			return fmt.Errorf("%s: %w", opts.file, err)
		}
	}
	// The lock needs the name, so the editor cannot ask for it.
	if err := manifest.ValidateStackName(importedManifest.Name); err != nil {
		return fmt.Errorf("%s: %w: give another one with --name", opts.file, err)
	}

	progressPrinter := progress.NewTextPrinter(nemoCli.Err())
	unlockManifest, err := nemoCli.LockManifest(ctx, importedManifest.Name, "stack import", opts.lock, progressPrinter)
	if err != nil {
		return err
	}
	defer unlockManifest()

	// Only a stack that is not saved yet can be written at once. A saved manifest may be the
	// only file that has the place of the records of its stack.
	manifestStore := nemoCli.ManifestStore()
	savedManifest, err := manifestStore.Load(importedManifest.Name)
	isSaved := err == nil
	if err != nil && !errors.Is(err, errdefs.ErrNotFound) {
		return fmt.Errorf("stack %s is already saved, but its manifest cannot be read: %w\n  This manifest may have the location of the records of the stack. Correct it, or remove the file, then import again", importedManifest.Name, err)
	}

	if opensEditor {
		err := openEditor(ctx, nemoCli, importedManifest, editor.ModeImport)
		if err != nil {
			return fmt.Errorf("stack %s was not imported: %w", importedManifest.Name, err)
		}
	}

	// If the imported manifest gives another place for the records, copy them there. The
	// former place keeps them, because the manifest of somebody else may still give it.
	// Records in the home are not copied here: the next command that changes the stack finds
	// them and moves them.
	if isSaved && savedManifest.Records != "" && savedManifest.RecordsLocation() != importedManifest.RecordsLocation() {
		nemoEngine, err := nemoCli.NewEngine(opts.lock.EngineOption())
		if err != nil {
			return err
		}
		savedStack := engine.Stack{Manifest: savedManifest}
		importedStack := engine.Stack{Manifest: importedManifest}
		err = nemoEngine.CopyRecords(ctx, savedStack, importedStack, engine.CopyRecordsOptions{
			Events:    progressPrinter,
			Operation: "stack import",
		})
		var lockError *records.LockError
		if errors.As(err, &lockError) {
			_, savedRecordsInfo, _ := nemoEngine.GetRecords(ctx, savedStack) //nolint:errcheck // only the location is used
			if lockError.Location == savedRecordsInfo.Location {
				// The saved manifest is still the former one: the name of the stack gives
				// the records that are locked.
				return command.AddUnlockHint(err, "")
			}
		}
		if err != nil && opts.name != "" {
			// The file has another name: it does not give the records that are locked.
			return command.AddUnlockHintWithRecords(err, importedManifest.RecordsLocation())
		}
		if err != nil {
			return command.AddUnlockHint(err, opts.file)
		}
	}

	if err := manifestStore.Save(importedManifest); err != nil {
		return err
	}
	if err := manifestStore.SetCurrent(importedManifest.Name); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(nemoCli.Err(), "Saved the manifest of stack %s, which is now the current stack\n", importedManifest.Name)
	return nil
}
