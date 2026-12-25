package oci

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// testKeychain has one login.
type testKeychain struct {
	registryHost string
	username     string
	password     string
}

func (k testKeychain) Resolve(resource authn.Resource) (authn.Authenticator, error) {
	if resource.RegistryStr() != k.registryHost {
		return authn.Anonymous, nil
	}
	return authn.FromConfig(authn.AuthConfig{Username: k.username, Password: k.password}), nil
}

func TestPrivateRegistry(t *testing.T) {
	bench := newTestBench(t)
	bench.interceptRequests(func(w http.ResponseWriter, r *http.Request) bool {
		username, password, _ := r.BasicAuth()
		if username == "shop" && password == "s3cr3t" {
			return false
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="shop"`)
		w.WriteHeader(http.StatusUnauthorized)
		return true
	})
	registryHost := bench.registryHost()

	t.Run("the login of the registry", func(t *testing.T) {
		keychain := testKeychain{registryHost: registryHost, username: "shop", password: "s3cr3t"}
		bench.Source = Open(keychain).(*Source)
		bench.pushBundle("1.4.0", bench.registryAddress+"/shop/api")
		if _, err := bench.Pull(t.Context(), bench.registryAddress+"/shop/api:1.4.0", ""); err != nil {
			t.Error(err)
		}
	})

	for name, keychain := range map[string]authn.Keychain{
		"no login":      authn.NewMultiKeychain(),
		"another login": testKeychain{registryHost: registryHost, username: "shop", password: "guessed"},
	} {
		t.Run(name, func(t *testing.T) {
			bench.Source = Open(keychain).(*Source)
			bundleJSON, images := bench.buildBundle("1.4.0")
			_, pullError := bench.Pull(t.Context(), bench.registryAddress+"/shop/api:1.4.0", "")
			_, listTagsError := bench.ListTags(t.Context(), bench.registryAddress+"/shop/api")
			_, pushError := bench.Push(t.Context(), bundleJSON, images, bench.registryAddress+"/shop/api")
			for operation, err := range map[string]error{
				"a pull":         pullError,
				"a list of tags": listTagsError,
				"a push":         pushError,
			} {
				if !errors.Is(err, errdefs.ErrPrecondition) || !strings.Contains(err.Error(), "docker login "+registryHost) {
					t.Errorf("%s: expected an error that asks for a login, got %v", operation, err)
				}
				if strings.Contains(err.Error(), "guessed") {
					t.Errorf("%s: expected no password in the error, got %v", operation, err)
				}
			}
		})
	}
}
