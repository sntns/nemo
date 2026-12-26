package convert

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/opencontainers/go-digest"
)

// HashService returns the hash of what the containers of a service are created
// from. A container that has another one is created again. The hash has two parts
// with a point between them: the hash of the declaration, and the hash of the
// content of the configs and of the secrets. io.cnab.status may run without this
// content, and then compares the first part only.
func HashService(spec *ServiceSpec) (string, error) {
	files := slices.Clone(spec.Files)
	var contentDigests strings.Builder
	for i := range files {
		contentDigests.WriteString(files[i].Digest.String())
		files[i].Digest = ""
	}
	// The order of the fields is part of the hash.
	declaration, err := json.Marshal([]any{
		spec.Config,
		spec.Host,
		spec.Networking,
		spec.Platform,
		files,
	})
	if err != nil {
		return "", err
	}
	hash := digest.FromBytes(declaration).Encoded()
	if len(files) > 0 {
		hash += "." + digest.FromString(contentDigests.String()).Encoded()
	}
	return hash, nil
}
