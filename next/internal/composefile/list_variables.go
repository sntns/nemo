package composefile

import (
	"fmt"
	"maps"
	"slices"

	"github.com/compose-spec/compose-go/v2/template"
	"go.yaml.in/yaml/v3"
)

// ListVariables returns the names of the variables that a document uses, such as
// TAG for "image: web:${TAG}".
func ListVariables(document *yaml.Node) ([]string, error) {
	var config map[string]any
	if err := document.Decode(&config); err != nil {
		return nil, fmt.Errorf("reading the variables: %w", err)
	}
	variables := template.ExtractVariables(config, template.DefaultPattern)
	return slices.Sorted(maps.Keys(variables)), nil
}
