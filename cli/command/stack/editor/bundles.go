package editor

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/sntns/nemo/pkg/bundle"
	"github.com/sntns/nemo/pkg/cnab"
	"github.com/sntns/nemo/pkg/installer"
)

// projectName is what Compose and Swarm accept as a stack's name.
var projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// layoutBundles are the bundles of the directory, by name: each NAME.oci
// layout that holds the bundle NAME, as the remote finds it.
func layoutBundles(ctx context.Context, directory string) (map[string]cnab.ExtendedBundle, error) {
	layouts, err := filepath.Glob(filepath.Join(directory, "*.oci"))
	if err != nil {
		return nil, err
	}
	definitions := map[string]cnab.ExtendedBundle{}
	for _, layout := range layouts {
		// A layout of an image, the installer's for one, is no bundle.
		pulled, err := bundle.Pull(ctx, bundle.Location{Transport: bundle.Layout, Path: layout})
		if name := strings.TrimSuffix(filepath.Base(layout), ".oci"); err == nil && pulled.Definition.Name == name {
			definitions[name] = pulled.Definition
		}
	}
	if len(definitions) == 0 {
		return nil, fmt.Errorf("%s holds no NAME.oci layout of a bundle NAME", directory)
	}
	return definitions, nil
}

// registryNamespace checks a registry and namespace: REGISTRY/NAMESPACE, what the editor writes the remote from.
func registryNamespace(value string) error {
	value = strings.TrimSuffix(value, "/")
	switch {
	case value == "":
		return errors.New("required")
	case strings.Contains(value, "://") || strings.Contains(value, "{{"):
		return errors.New("REGISTRY/NAMESPACE alone, such as registry.example.com/shop: nemo writes the remote from it")
	}
	if _, err := cnab.ParseOCIReference(value + "/bundle"); err != nil {
		return errors.New("REGISTRY/NAMESPACE, in lowercase, such as registry.example.com/shop")
	}
	return nil
}

// volumeTypes are the x-nemo-volume types the bundles' composes use.
func volumeTypes(definitions []cnab.ExtendedBundle) []string {
	types := map[string]bool{}
	for _, definition := range definitions {
		if definition.Compose == nil {
			continue
		}
		for _, document := range definition.Compose.Documents {
			volumes, _ := document.Config["volumes"].(map[string]any)
			for _, volume := range volumes {
				config, _ := volume.(map[string]any)
				claim, _ := config[installer.VolumeExtension].(map[string]any)
				if volumeType, ok := claim["type"].(string); ok {
					types[volumeType] = true
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(types))
}
