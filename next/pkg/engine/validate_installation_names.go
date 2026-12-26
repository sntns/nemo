package engine

import (
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// validateInstallationNames refuses a name that no installation can have, and one
// that is given twice.
func validateInstallationNames(installationNames []string) error {
	seenNames := map[string]bool{}
	for _, installationName := range installationNames {
		if err := manifest.ValidateInstallationName(installationName); err != nil {
			return err
		}
		if seenNames[installationName] {
			return errdefs.Errorf(errdefs.ErrInvalid, "installation %s is given twice", installationName)
		}
		seenNames[installationName] = true
	}
	return nil
}
