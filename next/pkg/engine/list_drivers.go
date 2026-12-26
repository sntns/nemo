package engine

import (
	"maps"
	"slices"
)

// ListDrivers returns the names that a manifest may give in installer.driver.
func (e *Engine) ListDrivers() []string {
	return slices.Sorted(maps.Keys(e.plugins.Drivers))
}
