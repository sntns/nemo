package records

// ListOutputs returns the last value of each output, by installation, for the
// installations that are present.
func (s *StackRecords) ListOutputs() map[string]map[string]string {
	if s == nil {
		return nil
	}
	outputsByInstallation := map[string]map[string]string{}
	for installationName, installation := range s.Installations {
		if !installation.IsPresent() {
			continue
		}
		for outputName, output := range installation.Outputs {
			if output.Value == nil {
				continue
			}
			if outputsByInstallation[installationName] == nil {
				outputsByInstallation[installationName] = map[string]string{}
			}
			outputsByInstallation[installationName][outputName] = string(*output.Value)
		}
	}
	return outputsByInstallation
}
