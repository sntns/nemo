// Package command holds what the commands of nemo share: the CLI they run with,
// the flags they have in common, and how they print progress and results.
package command

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/moby/term"
	"github.com/spf13/pflag"

	"github.com/sntns/nemo/next/cli/stack/store"
	"github.com/sntns/nemo/next/cli/version"
	"github.com/sntns/nemo/next/pkg/engine"
)

// NemoCli holds the streams, the home and the engine settings that every command
// runs with.
type NemoCli struct {
	in            io.Reader
	out           io.Writer
	err           io.Writer
	home          string
	version       string
	engineOptions []engine.Option
}

// NewNemoCli returns a NemoCli that uses the standard streams, the default home
// and the version of this build, unless an option says otherwise.
func NewNemoCli(opts ...CLIOption) (*NemoCli, error) {
	// On Windows, this makes the console understand the escape sequences.
	stdin, stdout, stderr := term.StdStreams()
	cli := &NemoCli{
		in:      stdin,
		out:     stdout,
		err:     stderr,
		version: version.Version(),
	}
	for _, opt := range opts {
		opt(cli)
	}
	if cli.home == "" {
		home, err := defaultHome()
		if err != nil {
			return nil, err
		}
		cli.home = home
	}
	return cli, nil
}

// AddFlags adds the flags that every command has.
func (cli *NemoCli) AddFlags(flags *pflag.FlagSet) {
	flags.Func("home", "the `FOLDER` of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)", func(home string) error {
		if home == "" {
			return errors.New("must not be empty")
		}
		cli.home = home
		return nil
	})
}

// In returns the reader of what the person types.
func (cli *NemoCli) In() io.Reader { return cli.in }

// Out returns the writer for the result of a command.
func (cli *NemoCli) Out() io.Writer { return cli.out }

// Err returns the writer for progress, warnings and errors.
func (cli *NemoCli) Err() io.Writer { return cli.err }

// Version returns the version of nemo.
func (cli *NemoCli) Version() string { return cli.version }

// ManifestStore returns the store of the stacks that are used by their name.
func (cli *NemoCli) ManifestStore() *store.Store {
	return store.New(cli.home)
}

// NewEngine returns an engine for the home of the CLI. The options given here win
// over those of the CLI.
func (cli *NemoCli) NewEngine(opts ...engine.Option) (*engine.Engine, error) {
	engineOptions := []engine.Option{
		engine.WithHome(cli.home),
		engine.WithVersion(cli.version),
	}
	engineOptions = append(engineOptions, cli.engineOptions...)
	engineOptions = append(engineOptions, opts...)
	return engine.New(engineOptions...)
}

// defaultHome returns NEMO_HOME, or ~/.nemo.
func defaultHome() (string, error) {
	if home := os.Getenv("NEMO_HOME"); home != "" {
		return home, nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(userHome, ".nemo"), nil
}
