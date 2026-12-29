package records

import (
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/sntns/nemo/pkg/errdefs"
)

// Other people can write the records. Their names are shown in messages, some of them in a
// command to copy, so they have no space, no line break and no quote.
var (
	installationNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)
	targetPattern           = regexp.MustCompile(`^[a-z0-9_-]+ [a-zA-Z0-9._:@/+-]+$`)
	// The path of a bundle on a disk may have any character that is printed.
	bundleAddressPattern = regexp.MustCompile(`^((docker://)?[a-zA-Z0-9._:@/+\[\]-]+|(oci:|/|\\|[a-zA-Z]:\\)[^[:cntrl:]]+)$`)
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

	for installationName, installation := range stackRecords.Installations {
		if err := checkInstallation(stackName, installationName, "", installation); err != nil {
			return nil, err
		}
	}
	for targetName, otherTarget := range stackRecords.OtherTargets {
		if !targetPattern.MatchString(targetName) {
			return nil, newDamagedError(stackName, fmt.Sprintf("%q is not a target", targetName))
		}
		if otherTarget == nil {
			return nil, newDamagedError(stackName, "target "+targetName+" is empty")
		}
		if otherTarget.Installations == nil {
			otherTarget.Installations = map[string]*Installation{}
		}
		for installationName, installation := range otherTarget.Installations {
			if err := checkInstallation(stackName, installationName, " on "+targetName, installation); err != nil {
				return nil, err
			}
		}
	}
	for targetName := range stackRecords.Addresses {
		if !targetPattern.MatchString(targetName) {
			return nil, newDamagedError(stackName, fmt.Sprintf("%q is not a target", targetName))
		}
	}
	return &stackRecords, nil
}

// checkInstallation returns an error if the document has null instead of an installation,
// or a name or an address that nemo never writes. place is where the installation is in the document, such
// as " on swarm k2x9".
func checkInstallation(stackName, installationName, place string, installation *Installation) error {
	if !installationNamePattern.MatchString(installationName) {
		return newDamagedError(stackName, fmt.Sprintf("%q is not the name of an installation", installationName))
	}
	if installation == nil {
		return newDamagedError(stackName, "installation "+installationName+place+" is empty")
	}
	targetIDs := []TargetID{installation.LastAppliedRun.Target}
	addresses := []string{installation.Bundle.Address, installation.Bundle.Repository}
	if installation.PendingRun != nil {
		targetIDs = append(targetIDs, installation.PendingRun.Target)
		addresses = append(addresses, installation.PendingRun.Bundle.Address, installation.PendingRun.Bundle.Repository)
	}
	for _, run := range installation.Runs {
		targetIDs = append(targetIDs, run.Target)
	}
	for _, targetID := range targetIDs {
		if !targetID.IsZero() && !targetPattern.MatchString(targetID.String()) {
			return newDamagedError(stackName, fmt.Sprintf("%q is not a target", targetID))
		}
	}
	for _, address := range addresses {
		if address != "" && !bundleAddressPattern.MatchString(address) {
			return newDamagedError(stackName, fmt.Sprintf("%q is not the address of a bundle", address))
		}
	}
	return nil
}

func newDamagedError(stackName, reason string) error {
	return errdefs.Errorf(errdefs.ErrIntegrity, "the records of stack %s are damaged: %s. Restore a copy of the records, or move them away: the next up will create new records", stackName, reason)
}
