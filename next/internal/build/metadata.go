package build

import (
	"github.com/cnabio/cnab-go/bundle"

	"github.com/sntns/nemo/next/pkg/cnab"
)

// MetadataKey is the block of a compose file that describes the bundle.
const MetadataKey = "x-nemo-bundle"

type metadata struct {
	Name        string              `json:"name"`
	Version     string              `json:"version,omitempty"`
	Description string              `json:"description,omitempty"`
	License     string              `json:"license,omitempty"`
	Keywords    []string            `json:"keywords,omitempty"`
	Maintainers []bundle.Maintainer `json:"maintainers,omitempty"`
	// Dependencies are the bundles that it requires, as io.cnab.dependencies
	// has them.
	Dependencies *cnab.Dependencies `json:"dependencies,omitempty"`
	// Outputs are what it gives the bundles that require it.
	Outputs map[string]output `json:"outputs,omitempty"`
	// Parameters are those that an output of another bundle gives.
	Parameters map[string]parameter `json:"parameters,omitempty"`
}

type output struct {
	Description string `json:"description,omitempty"`
	// Value is a text with variables, as those of the services. An empty text is
	// a value, and nil is none.
	Value     *string `json:"value"`
	Sensitive bool    `json:"sensitive,omitempty"`
}

type parameter struct {
	// Source is an output of a bundle that this one requires, by its name in
	// dependencies.requires.
	Source struct {
		Dependency string `json:"dependency"`
		Output     string `json:"output"`
	} `json:"source"`
}
