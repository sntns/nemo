// Package command holds what nemo's commands run with: the Cli.
package command

import (
	"cmp"
	"errors"
	"io"
	"os"

	"github.com/docker/cli/cli/streams"

	cliflags "github.com/sntns/nemo/cli/flags"
	"github.com/sntns/nemo/pkg/nemo"
	"github.com/sntns/nemo/pkg/stack"
	"github.com/sntns/nemo/pkg/storage/file"
)

// Streams is the standard streams of the commands.
type Streams interface {
	In() *streams.In
	Out() *streams.Out
	Err() *streams.Out
}

// Cli is what every nemo command runs with.
type Cli interface {
	Streams
	Options() *cliflags.ClientOptions
	Home() (string, error)
	StackStore() (*stack.Store, error)
	StackName(given string) (string, error)
	Stack(path, name string) (stack.Stack, error)
	API(options nemo.Options) (*nemo.Nemo, error)
}

// NemoCli is the Cli of the nemo command.
type NemoCli struct {
	in      *streams.In
	out     *streams.Out
	err     *streams.Out
	options *cliflags.ClientOptions
}

var _ Cli = (*NemoCli)(nil)

// CLIOption changes a NemoCli.
type CLIOption func(*NemoCli)

// WithOutputStream sets the stream the commands print to.
func WithOutputStream(out io.Writer) CLIOption {
	return func(cli *NemoCli) { cli.out = streams.NewOut(out) }
}

// WithErrorStream sets the stream of the progress and the errors.
func WithErrorStream(err io.Writer) CLIOption {
	return func(cli *NemoCli) { cli.err = streams.NewOut(err) }
}

// NewNemoCli returns a NemoCli on the standard streams, which ops change.
func NewNemoCli(ops ...CLIOption) *NemoCli {
	cli := &NemoCli{
		in:      streams.NewIn(os.Stdin),
		out:     streams.NewOut(os.Stdout),
		err:     streams.NewOut(os.Stderr),
		options: cliflags.NewClientOptions(),
	}
	for _, op := range ops {
		op(cli)
	}
	return cli
}

// Initialize sets the options the commands run with, which the flags fill,
// and the logging level.
func (cli *NemoCli) Initialize(opts *cliflags.ClientOptions) error {
	cli.options = opts
	if opts.Debug {
		return cliflags.SetLogLevel("debug")
	}
	return cliflags.SetLogLevel(opts.LogLevel)
}

func (cli *NemoCli) In() *streams.In   { return cli.in }
func (cli *NemoCli) Out() *streams.Out { return cli.out }
func (cli *NemoCli) Err() *streams.Out { return cli.err }

func (cli *NemoCli) Options() *cliflags.ClientOptions { return cli.options }

// Home is where nemo keeps its files: --home, else NEMO_HOME, else ~/.nemo.
func (cli *NemoCli) Home() (string, error) {
	if cli.options.Home != "" {
		return cli.options.Home, nil
	}
	return file.DefaultRoot()
}

// StackStore is the store of the stacks of nemo's home.
func (cli *NemoCli) StackStore() (*stack.Store, error) {
	home, err := cli.Home()
	if err != nil {
		return nil, err
	}
	return stack.NewStore(home), nil
}

// StackName is the stack given, else --stack, else the current one.
func (cli *NemoCli) StackName(given string) (string, error) {
	if given = cmp.Or(given, cli.options.Stack); given != "" {
		return given, nil
	}
	store, err := cli.StackStore()
	if err != nil {
		return "", err
	}
	current, err := store.Current()
	if err != nil {
		return "", err
	}
	if current == "" {
		return "", errors.New("no current stack: create one with nemo stack create, import one with nemo stack import, or give one with --stack")
	}
	return current, nil
}

// Stack is the stack of the file given, else the stored stack of that
// name, else of --stack, else the current one.
func (cli *NemoCli) Stack(path, name string) (stack.Stack, error) {
	if path != "" && cmp.Or(name, cli.options.Stack) != "" {
		return stack.Stack{}, errors.New("give the stack file or the stack's name, not both")
	}
	if path != "" {
		return stack.Load(path)
	}
	name, err := cli.StackName(name)
	if err != nil {
		return stack.Stack{}, err
	}
	store, err := cli.StackStore()
	if err != nil {
		return stack.Stack{}, err
	}
	return store.Load(name)
}

// API is nemo's API on nemo's home.
func (cli *NemoCli) API(options nemo.Options) (*nemo.Nemo, error) {
	if options.Home == "" {
		home, err := cli.Home()
		if err != nil {
			return nil, err
		}
		options.Home = home
	}
	return nemo.New(options)
}
