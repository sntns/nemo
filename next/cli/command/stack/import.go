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
	"github.com/sntns/nemo/next/pkg/event"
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
	nameInFile := importedManifest.Name
	if opts.name != "" {
		importedManifest.Name = opts.name
	}
	if opts.remote != "" {
		// The manifest is saved, then read from another folder.
		importedManifest.Remote = manifest.MakeAddressAbsolute(opts.remote, "")
	}

	opensEditor := !opts.skipsEditor && canOpenEditor(nemoCli)
	nameError := manifest.ValidateStackName(importedManifest.Name)
	if !opensEditor {
		if nameError != nil {
			return fmt.Errorf("%s: %w: give another one with --name", opts.file, nameError)
		}
		if err := importedManifest.Validate(); err != nil {
			return fmt.Errorf("%s: %w", opts.file, err)
		}
	}

	progressPrinter := progress.NewTextPrinter(nemoCli.Err())
	unlockManifest := func() {}
	defer func() { unlockManifest() }()
	var savedManifest *manifest.Manifest
	if nameError == nil {
		unlockManifest, savedManifest, err = lockSavedManifest(ctx, nemoCli, importedManifest.Name, opts.lock, progressPrinter)
		if err != nil {
			return err
		}
	}

	if opensEditor {
		nameBefore := importedManifest.Name
		if err := openEditor(ctx, nemoCli, importedManifest, editor.ModeImport); err != nil {
			return fmt.Errorf("%s was not imported: %w", opts.file, err)
		}
		if importedManifest.Name != nameBefore {
			unlockManifest()
			unlockManifest, savedManifest, err = lockSavedManifest(ctx, nemoCli, importedManifest.Name, opts.lock, progressPrinter)
			if err != nil {
				return err
			}
			if savedManifest != nil {
				// Another command saved it while the editor was open.
				return errdefs.Errorf(errdefs.ErrConflict, "stack %s already exists: to change it, run nemo stack edit %s", importedManifest.Name, importedManifest.Name)
			}
		}
	}

	// If the imported manifest gives another place for the records, copy them there. The
	// former place keeps them, because the manifest of somebody else may still give it.
	// Records in the home are not copied here: the next command that changes the stack finds
	// them and moves them.
	if savedManifest != nil && savedManifest.Records != "" && savedManifest.RecordsLocation() != importedManifest.RecordsLocation() {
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
		if err != nil && importedManifest.Name != nameInFile {
			// The file has another name: it does not give the records that are locked.
			return command.AddUnlockHintWithRecords(err, importedManifest.RecordsLocation())
		}
		if err != nil {
			return command.AddUnlockHint(err, opts.file)
		}
	}

	manifestStore := nemoCli.ManifestStore()
	if err := manifestStore.Save(importedManifest); err != nil {
		return err
	}
	if err := manifestStore.SetCurrent(importedManifest.Name); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(nemoCli.Err(), "Saved the manifest of stack %s, which is now the current stack\n", importedManifest.Name)
	return nil
}

// lockSavedManifest takes the lock of the saved manifest of a stack, and returns this
// manifest, or nil if there is none. unlock is never nil. Only a stack that is not saved yet
// can be written at once: a saved manifest may be the only file that has the place of the
// records of its stack.
func lockSavedManifest(ctx context.Context, nemoCli *command.NemoCli, stackName string, lockOptions command.LockOptions, progressPrinter event.Sink) (unlock func(), savedManifest *manifest.Manifest, err error) {
	unlock, err = nemoCli.LockManifest(ctx, stackName, "stack import", lockOptions, progressPrinter)
	if err != nil {
		return func() {}, nil, err
	}
	savedManifest, err = nemoCli.ManifestStore().Load(stackName)
	if errors.Is(err, errdefs.ErrNotFound) {
		return unlock, nil, nil
	}
	if err != nil {
		return unlock, nil, fmt.Errorf("stack %s is already saved, but its manifest cannot be read: %w\n  This manifest may have the location of the records of the stack. Correct it, or remove the file, then import again", stackName, err)
	}
	return unlock, savedManifest, nil
}
