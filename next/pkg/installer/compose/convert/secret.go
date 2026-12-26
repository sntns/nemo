package convert

import (
	"fmt"
	"os"
	"path"
	"strconv"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/opencontainers/go-digest"
)

// convertSecrets converts the secrets of a service. A secret without an absolute
// path goes in /run/secrets.
func convertSecrets(serviceConfig types.ServiceConfig, secrets types.Secrets) ([]File, error) {
	var files []File
	for _, secretReference := range serviceConfig.Secrets {
		secret, ok := secrets[secretReference.Source]
		if !ok {
			return nil, fmt.Errorf("undefined secret %q", secretReference.Source)
		}
		file := File{
			Path: secretReference.Target,
			Mode: defaultFileMode,
		}

		// Path
		if file.Path == "" {
			file.Path = secretReference.Source
		}
		if !path.IsAbs(file.Path) {
			file.Path = path.Join("/run/secrets", file.Path)
		}

		// Content
		if !secret.External {
			file.Data = []byte(secret.Content)
		}
		file.Digest = digest.FromBytes(file.Data)

		// Owner and mode
		if secretReference.UID != "" {
			userID, err := strconv.Atoi(secretReference.UID)
			if err != nil {
				return nil, fmt.Errorf("secret %s uid: %w", secretReference.Source, err)
			}
			file.UID = userID
		}
		if secretReference.GID != "" {
			groupID, err := strconv.Atoi(secretReference.GID)
			if err != nil {
				return nil, fmt.Errorf("secret %s gid: %w", secretReference.Source, err)
			}
			file.GID = groupID
		}
		if secretReference.Mode != nil {
			file.Mode = os.FileMode(*secretReference.Mode)
		}

		files = append(files, file)
	}
	return files, nil
}
