// Package opts holds the types and parsers of the commands' flags.
package opts

import (
	"fmt"
	"strings"
)

// KeyValues parses NAME=VALUE flags, flag naming them in the errors.
func KeyValues(flag string, values []string) (map[string]string, error) {
	result := map[string]string{}
	for _, pair := range values {
		name, value, ok := strings.Cut(pair, "=")
		if !ok || name == "" {
			return nil, fmt.Errorf("%s %q: expected NAME=VALUE", flag, pair)
		}
		result[name] = value
	}
	return result, nil
}
