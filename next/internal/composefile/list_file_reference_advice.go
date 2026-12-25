package composefile

import (
	"go.yaml.in/yaml/v3"
)

// ListFileReferenceAdvice returns the places of a document that name a file, such
// as services.web.env_file. Neither a bundle nor an override contains files, so
// each place comes with an advice for the user: what to write instead.
// composeFileAdvice is the advice for a place that names another compose file.
func ListFileReferenceAdvice(document *yaml.Node, composeFileAdvice string) map[string]string {
	adviceByPlace := map[string]string{}

	if hasFileName(FindValue(document, "include")) {
		adviceByPlace["include"] = composeFileAdvice
	}

	for configName, config := range IterateKeys(FindValue(document, "configs")) {
		if hasFileName(FindValue(config, "file")) {
			adviceByPlace["configs."+configName+".file"] = "use content or environment"
		}
	}

	for secretName, secret := range IterateKeys(FindValue(document, "secrets")) {
		if hasFileName(FindValue(secret, "file")) {
			adviceByPlace["secrets."+secretName+".file"] = "use environment, and give the value as a credential"
		}
	}

	for serviceName, service := range IterateKeys(FindValue(document, "services")) {
		if hasFileName(FindValue(service, "env_file")) {
			adviceByPlace["services."+serviceName+".env_file"] = "use environment"
		}
		if hasFileName(FindValue(service, "label_file")) {
			adviceByPlace["services."+serviceName+".label_file"] = "use labels"
		}
		if hasFileName(FindValue(service, "extends", "file")) {
			adviceByPlace["services."+serviceName+".extends.file"] = composeFileAdvice
		}
	}

	return adviceByPlace
}

// hasFileName reports whether a value names a file. A missing value, null, !reset
// and an empty list name none.
func hasFileName(value *yaml.Node) bool {
	if value == nil || value.Tag == "!!null" || value.Tag == "!reset" {
		return false
	}
	return value.Kind != yaml.SequenceNode || len(value.Content) > 0
}
