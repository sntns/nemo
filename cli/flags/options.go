// Package flags holds the options every nemo command takes.
package flags

import (
	"fmt"

	"github.com/sirupsen/logrus"
	"github.com/spf13/pflag"
)

// ClientOptions are the options every nemo command takes.
type ClientOptions struct {
	Home     string
	Stack    string
	Debug    bool
	LogLevel string
}

// NewClientOptions returns a new ClientOptions.
func NewClientOptions() *ClientOptions {
	return &ClientOptions{}
}

// InstallFlags adds the flags of the options to flags.
func (o *ClientOptions) InstallFlags(flags *pflag.FlagSet) {
	flags.StringVar(&o.Home, "home", "", "where nemo keeps its files (default: NEMO_HOME, else ~/.nemo)")
	flags.StringVar(&o.Stack, "stack", "", `name of the stack (default: the current one, set with "nemo stack use")`)
	flags.BoolVarP(&o.Debug, "debug", "D", false, "enable debug mode")
	flags.StringVarP(&o.LogLevel, "log-level", "l", "warn", `set the logging level ("debug", "info", "warn", "error", "fatal")`)
}

// SetLogLevel sets the logrus logging level.
func SetLogLevel(logLevel string) error {
	level, err := logrus.ParseLevel(logLevel)
	if err != nil {
		return fmt.Errorf("unable to parse logging level: %s", logLevel)
	}
	logrus.SetLevel(level)
	return nil
}
