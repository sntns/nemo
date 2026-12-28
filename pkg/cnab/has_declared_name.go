package cnab

import "go.yaml.in/yaml/v3"

// HasDeclaredName returns true if the bundle or its override gives a name to a network
// or to a volume. Otherwise, compose makes the name of its key. section is networks or
// volumes.
func (compose Compose) HasDeclaredName(section, key, override string) (bool, error) {
	for _, composeDocument := range compose.Documents {
		resources, _ := composeDocument.Config[section].(map[string]any)
		resource, _ := resources[key].(map[string]any)
		if resource["name"] != nil {
			return true, nil
		}
	}

	document, err := parseOverride(override)
	if err != nil {
		return false, err
	}
	resource := findMappingValue(findMappingValue(document, section), key)
	name := findMappingValue(resource, "name")
	return name != nil && name.Kind == yaml.ScalarNode && name.Tag != "!!null" && name.Tag != "!reset", nil
}
