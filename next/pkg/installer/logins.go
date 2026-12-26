package installer

import (
	"fmt"

	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/types/registry"

	"github.com/sntns/nemo/next/pkg/cnab"
)

// Logins has the logins to pull the images with. The key is the registry.
type Logins map[string]registry.AuthConfig

// EncodeLogin returns the login for the registry of an image, encoded for the API
// of Docker. It is empty if there is no login for this registry.
func (l Logins) EncodeLogin(image string) (string, error) {
	if len(l) == 0 {
		return "", nil
	}
	reference, err := cnab.ParseOCIReference(image)
	if err != nil {
		return "", fmt.Errorf("image %s: %w", image, err)
	}
	login, ok := l[reference.Registry()]
	if !ok {
		return "", nil
	}
	return authconfig.Encode(login)
}
