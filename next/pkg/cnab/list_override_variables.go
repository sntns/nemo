package cnab

import (
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ListOverrideVariables returns the variables that the secrets and the configs of an
// override take their content from: their key environment.
func ListOverrideVariables(override string) ([]string, error) {
	document, err := parseOverride(override)
	if err != nil {
		return nil, err
	}

	var variables []string
	for _, section := range []string{"secrets", "configs"} {
		for _, object := range listMappingEntries(findMappingValue(document, section)) {
			environment := findMappingValue(object.value, "environment")
			if environment == nil || environment.Kind != yaml.ScalarNode {
				continue
			}
			if !slices.Contains(variables, environment.Value) {
				variables = append(variables, environment.Value)
			}
		}
	}
	slices.Sort(variables)
	return variables, nil
}

// FormatCredentialName returns the name of the credential that fills a variable of an
// override: TLS_KEY is tls-key.
func FormatCredentialName(variable string) string {
	return strings.ToLower(strings.ReplaceAll(variable, "_", "-"))
}
