package convert

import (
	"fmt"
	"os"
	"path"
	"strconv"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/opencontainers/go-digest"
)

// convertConfigs converts the configs of a service. A config without an absolute
// path goes at the root of the container.
func convertConfigs(serviceConfig types.ServiceConfig, configs types.Configs) ([]File, error) {
	var files []File
	for _, configReference := range serviceConfig.Configs {
		config, ok := configs[configReference.Source]
		if !ok {
			return nil, fmt.Errorf("undefined config %q", configReference.Source)
		}
		file := File{
			Path: configReference.Target,
			Mode: defaultFileMode,
		}

		// Path
		if file.Path == "" {
			file.Path = configReference.Source
		}
		if !path.IsAbs(file.Path) {
			file.Path = path.Join("/", file.Path)
		}

		// Content
		if !config.External {
			file.Data = []byte(config.Content)
		}
		file.Digest = digest.FromBytes(file.Data)

		// Owner and mode
		if configReference.UID != "" {
			userID, err := strconv.Atoi(configReference.UID)
			if err != nil {
				return nil, fmt.Errorf("config %s uid: %w", configReference.Source, err)
			}
			file.UID = userID
		}
		if configReference.GID != "" {
			groupID, err := strconv.Atoi(configReference.GID)
			if err != nil {
				return nil, fmt.Errorf("config %s gid: %w", configReference.Source, err)
			}
			file.GID = groupID
		}
		if configReference.Mode != nil {
			file.Mode = os.FileMode(*configReference.Mode)
		}

		files = append(files, file)
	}
	return files, nil
}
