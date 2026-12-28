package command

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/spf13/pflag"

	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// StackOptions are the flags that select the stack of a command: a manifest
// file, the name of a saved stack, or neither for the current stack.
type StackOptions struct {
	File string
	Name string
}

// AddFlags adds --file and --stack.
func (o *StackOptions) AddFlags(flags *pflag.FlagSet) {
	flags.StringVarP(&o.File, "file", "f", "", "the manifest of the stack, a YAML `FILE` that nemo does not modify")
	flags.StringVar(&o.Name, "stack", "", "the `NAME` of a saved stack (default: the current stack)")
}

// FormatFlags returns the flags that select the same stack, to print after
// another command. They start with a space, and are empty for the current stack.
func (o StackOptions) FormatFlags() string {
	switch {
	case o.File != "":
		return " -f " + quoteForShell(o.File)
	case o.Name != "":
		return " --stack " + o.Name
	default:
		return ""
	}
}

// LockOptions are the flags on the lock of the stack.
type LockOptions struct {
	Timeout time.Duration
}

// AddFlags adds --lock-timeout.
func (o *LockOptions) AddFlags(flags *pflag.FlagSet) {
	flags.DurationVar(&o.Timeout, "lock-timeout", engine.DefaultLockTimeout, "how long to wait for another command on the same stack to end")
}

// EngineOption returns the engine option for the lock.
func (o LockOptions) EngineOption() engine.Option {
	return engine.WithLockTimeout(o.Timeout)
}

// GetStackWithManifest returns the selected stack. It fails if the stack has no
// saved manifest.
func (cli *NemoCli) GetStackWithManifest(ctx context.Context, opts StackOptions) (engine.Stack, error) {
	stack, err := cli.GetStack(opts)
	if err != nil {
		return engine.Stack{}, err
	}
	if stack.Manifest != nil {
		return stack, nil
	}

	nemoEngine, err := cli.NewEngine()
	if err != nil {
		return engine.Stack{}, err
	}
	stackRecords, _, err := nemoEngine.GetRecords(ctx, stack)
	if err != nil {
		return engine.Stack{}, err
	}
	if stackRecords != nil {
		return engine.Stack{}, errdefs.Errorf(errdefs.ErrNotFound, "stack %s has no saved manifest, because it was run from a file: give the file with -f FILE, or save it with nemo stack import FILE", stack.Name)
	}
	return engine.Stack{}, errdefs.Errorf(errdefs.ErrNotFound, "stack %s not found: to list the stacks, run nemo stack ls", stack.Name)
}

// GetStack returns the selected stack. It only has a name if no manifest is
// saved, which is enough to read its records.
func (cli *NemoCli) GetStack(opts StackOptions) (engine.Stack, error) {
	if opts.File != "" {
		if IsRegistryReference(opts.File) || IsOCILayout(opts.File) || filepath.Base(opts.File) == "bundle.json" {
			return engine.Stack{}, errdefs.Errorf(errdefs.ErrInvalid, "-f takes the manifest of a stack, but %s is a bundle: to install a bundle, run nemo installation install NAME --bundle %s", opts.File, opts.File)
		}
		if opts.Name != "" {
			return engine.Stack{}, errdefs.Errorf(errdefs.ErrInvalid, "-f and --stack cannot be used together")
		}
		stackManifest, err := manifest.Load(opts.File)
		if err != nil {
			return engine.Stack{}, err
		}
		return engine.Stack{Manifest: stackManifest}, nil
	}

	stackName := opts.Name
	if stackName == "" {
		currentStackName, err := cli.ManifestStore().GetCurrent()
		if err != nil {
			return engine.Stack{}, err
		}
		if currentStackName == "" {
			return engine.Stack{}, errdefs.Errorf(errdefs.ErrInvalid, "no current stack: give a manifest with -f FILE, choose a saved stack with --stack NAME, or save a manifest with nemo stack import FILE")
		}
		stackName = currentStackName
	}
	stackManifest, err := cli.ManifestStore().Load(stackName)
	if err != nil {
		if errors.Is(err, errdefs.ErrNotFound) {
			return engine.Stack{Name: stackName}, nil
		}
		return engine.Stack{}, err
	}
	return engine.Stack{Manifest: stackManifest}, nil
}
