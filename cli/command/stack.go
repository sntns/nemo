package command

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/spf13/pflag"

	"github.com/sntns/nemo/pkg/engine"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/manifest"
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

// ParallelOptions are the flags on what runs at the same time.
type ParallelOptions struct {
	Parallelism int
}

// AddFlags adds --parallel.
func (o *ParallelOptions) AddFlags(flags *pflag.FlagSet) {
	flags.IntVar(&o.Parallelism, "parallel", engine.DefaultParallelism, "how many installers run at once, and how many images are sent at once with images: load")
}

// EngineOption returns the engine option for the parallelism.
func (o ParallelOptions) EngineOption() (engine.Option, error) {
	if o.Parallelism < 1 {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "invalid --parallel %d: must be at least 1", o.Parallelism)
	}
	return engine.WithParallelism(o.Parallelism), nil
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
