package dockerhost

import (
	"github.com/docker/cli/cli/config"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
)

// NewKeychain returns the logins of docker login, or of the variable
// DOCKER_AUTH_CONFIG; else those of podman login.
func NewKeychain() authn.Keychain {
	return authn.NewMultiKeychain(dockerKeychain{}, authn.DefaultKeychain)
}

var _ authn.Keychain = dockerKeychain{}

// dockerKeychain reads the logins as docker does. The DefaultKeychain ignores
// DOCKER_AUTH_CONFIG when there is no configuration file.
type dockerKeychain struct{}

func (dockerKeychain) Resolve(resource authn.Resource) (authn.Authenticator, error) {
	configuration, err := config.Load("")
	if err != nil {
		return nil, err
	}

	registryHost := resource.RegistryStr()
	if registryHost == name.DefaultRegistry {
		// docker login keeps the login of Docker Hub under another name.
		registryHost = authn.DefaultAuthKey
	}
	login, err := configuration.GetAuthConfig(registryHost)
	if err != nil {
		return authn.Anonymous, err
	}
	if login.Username == "" && login.IdentityToken == "" && login.RegistryToken == "" {
		return authn.Anonymous, nil
	}
	return authn.FromConfig(authn.AuthConfig{
		Username:      login.Username,
		Password:      login.Password,
		IdentityToken: login.IdentityToken,
		RegistryToken: login.RegistryToken,
	}), nil
}
