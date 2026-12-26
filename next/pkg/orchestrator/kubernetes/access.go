package kubernetes

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"

	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/clientcmd/api"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

// KubeconfigPath is the path of the kubeconfig in the container of an installer.
const KubeconfigPath = "/cnab/app/nemo/kubeconfig"

// GetAccess returns a kubeconfig that has only the context of the stack. The
// certificates and the token are in the kubeconfig, and not in other files. It
// returns an error if the credentials come from a program of this machine, because
// the installer does not have this program.
func (cluster *Orchestrator) GetAccess(context.Context) (target.Access, error) {
	clientConfig, err := cluster.clusterSettings.LoadClientConfig(cluster.config)
	if err != nil {
		return target.Access{}, err
	}
	kubeconfig, err := clientConfig.RawConfig()
	if err != nil {
		return target.Access{}, errdefs.NewInvalidFieldError(cluster.config.Settings.Place, "%v", err)
	}
	kubeconfig.CurrentContext = cmp.Or(cluster.clusterSettings.Context, kubeconfig.CurrentContext)
	err = errors.Join(api.MinifyConfig(&kubeconfig), api.FlattenConfig(&kubeconfig))
	if err != nil {
		return target.Access{}, errdefs.NewInvalidFieldError(cluster.config.Settings.Place, "%v", err)
	}

	var secrets [][]byte
	for userName, user := range kubeconfig.AuthInfos {
		if user.Exec != nil || user.AuthProvider != nil {
			return target.Access{}, errdefs.Errorf(errdefs.ErrUnsupported, "user %s of the kubeconfig gets its credentials from a program on this machine, which an installer cannot run: use a kubeconfig with a token or a certificate", userName)
		}
		if user.TokenFile != "" {
			// As kubectl does, take the token of the file if the user has both.
			fileContent, err := os.ReadFile(user.TokenFile)
			if err != nil {
				return target.Access{}, errdefs.NewInvalidFieldError(cluster.config.Settings.Place, "cannot read the tokenFile of user %s in the kubeconfig: %v", userName, err)
			}
			user.Token = strings.TrimSpace(string(fileContent))
			if user.Token == "" {
				return target.Access{}, errdefs.NewInvalidFieldError(cluster.config.Settings.Place, "the tokenFile of user %s in the kubeconfig is empty: %s", userName, user.TokenFile)
			}
			user.TokenFile = ""
		}
		// The key is secret in its own form, and in base64 as in the kubeconfig.
		encodedKey := base64.StdEncoding.EncodeToString(user.ClientKeyData)
		secrets = append(secrets, []byte(user.Token))
		secrets = append(secrets, []byte(user.Password))
		secrets = append(secrets, user.ClientKeyData)
		secrets = append(secrets, []byte(encodedKey))
	}
	kubeconfigFile, err := clientcmd.Write(kubeconfig)
	if err != nil {
		return target.Access{}, fmt.Errorf("writing the kubeconfig of the installer: %w", err)
	}
	return target.Access{
		Environment: map[string]string{"KUBECONFIG": KubeconfigPath},
		Files:       map[string][]byte{KubeconfigPath: kubeconfigFile},
		Secrets:     secrets,
	}, nil
}
