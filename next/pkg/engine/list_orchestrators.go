package engine

import (
	"maps"
	"slices"
)

// ListOrchestrators returns the names that a manifest may give in target, for a front
// end that checks them before it has a manifest.
func (e *Engine) ListOrchestrators() []string {
	return slices.Sorted(maps.Keys(e.plugins.Orchestrators))
}
