// Package source reads the values that a manifest refers to, on the machine
// that nemo runs on. The interface is secrets.Store of cnab-go. A program that
// uses nemo as a library may give its own implementation.
package source

import (
	"os"
	"strings"

	"github.com/cnabio/cnab-go/secrets"
	"github.com/cnabio/cnab-go/secrets/host"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

var (
	_ secrets.Store = (*HostStore)(nil)
	_ secrets.Store = (Func)(nil)
)

// HostStore reads an environment variable (env), a file (path), the output of a
// command (command), or a value written in the manifest (value). It is the host
// store of cnab-go, with a better error when a variable is not set: that of
// cnab-go does not name the variable, and it reads /token for the path $HOME/token.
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
	return h.SecretStore.Resolve(key, value)
}

// Func is a function used as a secrets.Store.
type Func func(key, value string) (string, error)

// Resolve calls the function.
func (f Func) Resolve(key, value string) (string, error) { return f(key, value) }
