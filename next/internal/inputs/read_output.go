package inputs

import "github.com/sntns/nemo/next/pkg/records"

// readOutput returns the last recorded value of an output of an installation, or the
// one that the manifest gives for an external installation. It returns false if
// there is none.
func (r Resolver) readOutput(stackRecords *records.StackRecords, installationName, outputName string) ([]byte, bool, error) {
	manifestInstallation, isListed := r.Manifest.FindInstallation(installationName)
	if isListed && manifestInstallation.External != nil {
		source, isGiven := manifestInstallation.External.Outputs[outputName]
		if !isGiven {
			return nil, false, nil
		}
		value, err := r.Sources.Resolve(source.Key, source.Value)
		if err != nil {
			return nil, false, err
		}
		return []byte(value), true, nil
	}

	if stackRecords == nil || stackRecords.Installations[installationName] == nil {
		return nil, false, nil
	}
	recordedOutput := stackRecords.Installations[installationName].Outputs[outputName]
	if recordedOutput.Value == nil {
		return nil, false, nil
	}
	return []byte(*recordedOutput.Value), true, nil
}
