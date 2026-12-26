package dockerhost

import (
	"fmt"

	"github.com/distribution/reference"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/types/registry"
)

// RegistryLogins are logins by the domain of their registry.
type RegistryLogins map[string]registry.AuthConfig

// Secrets returns the passwords and the tokens of the logins, which no text may show.
func (l RegistryLogins) Secrets() [][]byte {
	var secrets [][]byte
	for _, login := range l {
		if login.Password != "" {
			secrets = append(secrets, []byte(login.Password))
		}
		if login.IdentityToken != "" {
			secrets = append(secrets, []byte(login.IdentityToken))
		}
		if login.RegistryToken != "" {
			secrets = append(secrets, []byte(login.RegistryToken))
		}
	}
	return secrets
}

// ReadRegistryLogins returns the logins of a keychain to the registries of the images.
func ReadRegistryLogins(keychain authn.Keychain, images ...string) (RegistryLogins, error) {
	registryDomains := map[string]bool{}
	for _, image := range images {
		imageReference, err := reference.ParseNormalizedNamed(image)
		if err != nil {
			continue
		}
		registryDomains[reference.Domain(imageReference)] = true
	}

	registryLogins := RegistryLogins{}
	for registryDomain := range registryDomains {
		registryName, err := name.NewRegistry(registryDomain)
		if err != nil {
			return nil, fmt.Errorf("reading the login of %s: %w", registryDomain, err)
		}
		authenticator, err := keychain.Resolve(registryName)
		if err != nil {
			return nil, fmt.Errorf("reading the login of %s: %w", registryDomain, err)
		}
		login, err := authenticator.Authorization()
		if err != nil {
			return nil, fmt.Errorf("reading the login of %s: %w", registryDomain, err)
		}
		if *login == (authn.AuthConfig{}) {
			continue
		}
		registryLogins[registryDomain] = registry.AuthConfig{
			Username:      login.Username,
			Password:      login.Password,
			IdentityToken: login.IdentityToken,
			RegistryToken: login.RegistryToken,
			ServerAddress: registryDomain,
		}
	}
	return registryLogins, nil
}

// EncodeRegistryLogin returns the login of a keychain to the registry of an image,
// as Docker's API takes it with a pull.
func EncodeRegistryLogin(keychain authn.Keychain, image string) (string, error) {
	imageReference, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return "", err
	}
	registryLogins, err := ReadRegistryLogins(keychain, image)
	if err != nil {
		return "", err
	}
	return authconfig.Encode(registryLogins[reference.Domain(imageReference)])
}
