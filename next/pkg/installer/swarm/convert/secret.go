package convert

import (
	"fmt"
	"os"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/swarm"
)

// convertSecrets converts the secrets of a service. secretNames has the name of
// each secret on the Swarm, by its key in the compose document. The references do
// not have the ID of the secret, which exists only once the secret is created: the
// caller adds it.
func convertSecrets(serviceConfig types.ServiceConfig, secretNames map[string]string) ([]*swarm.SecretReference, error) {
	var swarmReferences []*swarm.SecretReference
	for _, secretReference := range serviceConfig.Secrets {
		secretName, ok := secretNames[secretReference.Source]
		if !ok {
			return nil, fmt.Errorf("undefined secret %q", secretReference.Source)
		}
		file := &swarm.SecretReferenceFileTarget{
			Name: secretReference.Source,
			UID:  "0",
			GID:  "0",
			Mode: 0o444,
		}
		if secretReference.Target != "" {
			file.Name = secretReference.Target
		}
		if secretReference.UID != "" {
			file.UID = secretReference.UID
		}
		if secretReference.GID != "" {
			file.GID = secretReference.GID
		}
		if secretReference.Mode != nil {
			file.Mode = os.FileMode(*secretReference.Mode)
		}
		swarmReferences = append(swarmReferences, &swarm.SecretReference{
			SecretName: secretName,
			File:       file,
		})
	}
	return swarmReferences, nil
}
