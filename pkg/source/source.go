// Package source reads the values that a manifest refers to, on the machine
// that nemo runs on. The interface is secrets.Store of cnab-go. A program that
// uses nemo as a library may give its own implementation.
package source

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/cnabio/cnab-go/secrets"
	"github.com/cnabio/cnab-go/secrets/host"

	"github.com/sntns/nemo/pkg/errdefs"
)

var (
	_ secrets.Store = (*HostStore)(nil)
	_ secrets.Store = (Func)(nil)
)

// HostStore reads an environment variable (env), a file (path), the output of a
// command (command), or a value written in the manifest (value). It is the host
// store of cnab-go, with a better error when a variable is not set: that of
// cnab-go does not name the variable, and it reads /token for the path $HOME/token.
// The value of a command is also only what it prints on stdout: cnab-go adds stderr.
type HostStore struct{ host.SecretStore }

// Resolve reads a value.
func (h *HostStore) Resolve(key, value string) (string, error) {
	if strings.EqualFold(key, host.SourceEnv) {
		if _, ok := os.LookupEnv(value); !ok {
			return "", errdefs.Errorf(errdefs.ErrNotFound, "environment variable %s is not set", value)
		}
	}
	if strings.EqualFold(key, host.SourcePath) {
		missingVariable := ""
		os.Expand(value, func(name string) string {
			if _, ok := os.LookupEnv(name); !ok {
				missingVariable = name
			}
			return ""
		})
		if missingVariable != "" {
			return "", errdefs.Errorf(errdefs.ErrNotFound, "environment variable %s is not set, and the path of a file contains it", missingVariable)
		}
	}
	if strings.EqualFold(key, host.SourceCommand) {
		return readCommandOutput(value)
	}
	return h.SecretStore.Resolve(key, value)
}

// readCommandOutput runs a command without a shell, with the arguments that cnab-go gives it.
func readCommandOutput(commandLine string) (string, error) {
	arguments := strings.Split(commandLine, " ")
	stdout, err := exec.Command(arguments[0], arguments[1:]...).Output()
	exitError := &exec.ExitError{}
	if errors.As(err, &exitError) && len(exitError.Stderr) > 0 {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exitError.Stderr)))
	}
	if err != nil {
		return "", err
	}
	return string(stdout), nil
}

// Func is a function used as a secrets.Store.
type Func func(key, value string) (string, error)

// Resolve calls the function.
func (f Func) Resolve(key, value string) (string, error) { return f(key, value) }
