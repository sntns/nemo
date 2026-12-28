package command

import (
	"io"

	"github.com/sntns/nemo/next/pkg/engine"
)

// CLIOption changes a setting of a NemoCli. It is given to NewNemoCli.
type CLIOption func(cli *NemoCli)

// WithInputStream sets where what the person types is read.
func WithInputStream(stdin io.Reader) CLIOption {
	return func(cli *NemoCli) { cli.in = stdin }
}

// WithOutputStream sets where results are written.
func WithOutputStream(stdout io.Writer) CLIOption {
	return func(cli *NemoCli) { cli.out = stdout }
}

// WithErrorStream sets where progress, warnings and errors are written.
func WithErrorStream(stderr io.Writer) CLIOption {
	return func(cli *NemoCli) { cli.err = stderr }
}

// WithHome sets the folder of the records and of the saved manifests.
func WithHome(home string) CLIOption {
	return func(cli *NemoCli) { cli.home = home }
}

// WithVersion sets the version that nemo reports and records.
func WithVersion(version string) CLIOption {
	return func(cli *NemoCli) { cli.version = version }
}

// WithEngineOptions adds options for every engine that the commands use.
func WithEngineOptions(opts ...engine.Option) CLIOption {
	return func(cli *NemoCli) { cli.engineOptions = append(cli.engineOptions, opts...) }
}
