package operation

import (
	"errors"

	"github.com/sntns/nemo/next/internal/dockerhost"
	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/target"
)

// ReadAndMaskRunSecrets returns what a run is given in addition to its inputs: the logins to
// the registries of its images, and the access to the target. From then on, the event bus masks
// their secrets and those of the inputs. If some cannot be read, the others are
// masked all the same, and the error says why.
func (b Builder) ReadAndMaskRunSecrets(runID string, resolvedInputs inputs.ResolvedInputs, bundle load.Bundle, installationName, action string) (dockerhost.RegistryLogins, *target.Access, error) {
	secrets := resolvedInputs.ListSecretValues()

	// gill pulls the images of its bundle, except those that nemo loads.
	var registryLogins dockerhost.RegistryLogins
	var loginsError error
	loginsParameter, isLoginsDeclared := bundle.Document.Parameters[contract.ParameterRegistryAuth]
	if bundle.IsBuiltByNemo() && bundle.ImageSources == nil && isLoginsDeclared && loginsParameter.AppliesTo(action) {
		registryLogins, loginsError = dockerhost.ReadRegistryLogins(b.Keychain, bundle.ListImages()...)
		secrets = append(secrets, registryLogins.Secrets()...)
	}

	var access *target.Access
	var accessError error
	if bundle.MustAccessTarget() {
		var targetAccess target.Access
		targetAccess, accessError = b.Access()
		secrets = append(secrets, targetAccess.Secrets...)
		access = &targetAccess
	}

	b.Events.RegisterRun(runID, EventNodeID(installationName, action), secrets)
	return registryLogins, access, errors.Join(loginsError, accessError)
}
