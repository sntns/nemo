package cnab

import "fmt"

// fileParametersExtensionKey is the extension that every bundle built by Porter
// requires. It says that a parameter can be the content of a file, which nemo
// writes at the path of the parameter. Its content is always empty.
const fileParametersExtensionKey = "sh.porter.file-parameters"

// CheckRequiredExtensions returns an error if the bundle requires an extension
// that nemo does not implement. ComposeExtension is one that must not be
// required: only the installer reads it, and a runtime refuses a bundle that
// requires an extension that it does not know.
func (b ExtendedBundle) CheckRequiredExtensions() error {
	for _, requiredName := range b.RequiredExtensions {
		if DependenciesExtension.Matches(requiredName) || DockerExtension.Matches(requiredName) || ParameterSourcesExtension.Matches(requiredName) {
			continue
		}
		if requiredName == fileParametersExtensionKey {
			continue
		}
		if ComposeExtension.Matches(requiredName) {
			return fmt.Errorf("%s must not be listed in requiredExtensions: it is read by the installer, and other CNAB runtimes would refuse the bundle", requiredName)
		}
		return fmt.Errorf("unsupported required extension: %s", requiredName)
	}
	return nil
}
