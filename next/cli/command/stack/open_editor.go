package stack

import (
	"context"
	"errors"
	"os"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/cli/command/formatter"
	"github.com/sntns/nemo/next/cli/command/stack/editor"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// canOpenEditor is true if a person can answer the editor.
func canOpenEditor(nemoCli *command.NemoCli) bool {
	return formatter.IsTerminal(nemoCli.In()) && formatter.IsTerminal(nemoCli.Out()) && formatter.CanMoveCursor(os.Environ())
}

// openEditor opens the editor on a manifest and changes it.
func openEditor(ctx context.Context, nemoCli *command.NemoCli, stackManifest *manifest.Manifest, mode editor.Mode) error {
	nemoEngine, err := nemoCli.NewEngine()
	if err != nil {
		return err
	}
	return editor.Edit(ctx, nemoEngine, stackManifest, editor.Options{
		Mode:        mode,
		IsNameTaken: func(stackName string) bool { return isStackSaved(nemoCli, stackName) },
		Input:       nemoCli.In(),
		Output:      nemoCli.Out(),
	})
}

// isStackSaved is true if a stack has this name, even if its manifest cannot be read.
func isStackSaved(nemoCli *command.NemoCli, stackName string) bool {
	_, err := nemoCli.ManifestStore().Load(stackName)
	return !errors.Is(err, errdefs.ErrNotFound)
}
