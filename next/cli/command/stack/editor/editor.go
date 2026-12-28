// Package editor changes the manifest of a stack on a terminal. It asks one question at a
// time, then shows the whole stack, where each line opens the question that changes it.
//
// model.go moves between the questions, questions.go lists them, and each one has its
// screen_*.go. draft.go has the manifest and what the editor read to ask its questions.
package editor

import (
	"context"
	"errors"
	"io"

	tea "charm.land/bubbletea/v2"

	"github.com/sntns/nemo/next/cli/command/formatter"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// ErrNotSaved is the error of a person who quits the editor without saving.
var ErrNotSaved = errors.New("the editor was closed without saving")

// Mode is what the editor is opened for.
type Mode int

const (
	// ModeCreate asks all the questions, then shows the stack.
	ModeCreate Mode = iota
	// ModeEdit shows the stack first.
	ModeEdit
	// ModeImport shows the stack first too.
	ModeImport
)

// Engine is what the editor asks an engine.Engine.
type Engine interface {
	InspectBundle(ctx context.Context, address string) (*engine.BundleInfo, error)
	ListTags(ctx context.Context, repository string) ([]string, error)
	ListOrchestrators() []string
	IsDockerTarget(target manifest.Target) bool
}

// Options are the settings of the editor.
type Options struct {
	Mode Mode
	// IsNameTaken tells if a stack has this name already. ModeEdit does not use it.
	IsNameTaken func(name string) bool
	Input       io.Reader
	Output      io.Writer
}

// Edit opens the editor on a manifest, and changes this manifest. If it returns an error,
// the manifest must not be used: it is ErrNotSaved if the person did not save.
func Edit(ctx context.Context, nemoEngine Engine, stackManifest *manifest.Manifest, options Options) error {
	width, height := formatter.GetTerminalSize(options.Output)
	if width == 0 || height == 0 {
		width, height = defaultWidth, defaultHeight
	}
	editorModel := newModel(newDraft(ctx, nemoEngine, stackManifest, options))
	program := tea.NewProgram(editorModel,
		tea.WithContext(ctx),
		tea.WithInput(options.Input),
		tea.WithOutput(options.Output),
		tea.WithWindowSize(width, height),
		tea.WithoutSignalHandler(),
	)
	if _, err := program.Run(); err != nil {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return err
	}
	if !editorModel.isSaved {
		return ErrNotSaved
	}
	return nil
}
