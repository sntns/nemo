package records

import (
	"encoding/json"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// Decode reads the document of a stack. It returns an error if the document is
// that of another stack, or if a newer nemo wrote it.
func Decode(stackName string, document []byte) (*StackRecords, error) {
	// Read only the version first, because the rest of a newer schema may not
	// decode.
	var header struct {
		SchemaVersion int    `json:"schemaVersion"`
		Writer        string `json:"writer"`
	}
	if err := json.Unmarshal(document, &header); err != nil {
		return nil, newDamagedError(stackName, err.Error())
	}
	if header.SchemaVersion > SchemaVersion {
		return nil, errdefs.Errorf(errdefs.ErrIntegrity, "the records of stack %s were written by %s with a newer schema version (%d): upgrade nemo", stackName, header.Writer, header.SchemaVersion)
	}
	if header.SchemaVersion < 1 {
		return nil, newDamagedError(stackName, "schemaVersion is missing")
	}

	var stackRecords StackRecords
	if err := json.Unmarshal(document, &stackRecords); err != nil {
		return nil, newDamagedError(stackName, err.Error())
	}
	if stackRecords.Name != stackName {
		return nil, errdefs.Errorf(errdefs.ErrIntegrity, "the records of stack %s are those of stack %s", stackName, stackRecords.Name)
	}

	// null instead of an installation or a target
	for installationName, installation := range stackRecords.Installations {
		if installation == nil {
			return nil, newDamagedError(stackName, "installation "+installationName+" is empty")
		}
	}
	for targetName, otherTarget := range stackRecords.OtherTargets {
		if otherTarget == nil {
			return nil, newDamagedError(stackName, "target "+targetName+" is empty")
		}
		for installationName, installation := range otherTarget.Installations {
			if installation == nil {
				return nil, newDamagedError(stackName, "installation "+installationName+" on "+targetName+" is empty")
			}
		}
	}
	return &stackRecords, nil
}

func newDamagedError(stackName, reason string) error {
	return errdefs.Errorf(errdefs.ErrIntegrity, "the records of stack %s are damaged: %s. Restore a copy of the records, or move them away: the next up will create new records", stackName, reason)
}
