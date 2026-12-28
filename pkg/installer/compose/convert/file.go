package convert

import (
	"os"

	"github.com/opencontainers/go-digest"
)

// defaultFileMode is the mode of a config or of a secret that gives none.
const defaultFileMode os.FileMode = 0o444

// File is a config or a secret of a service. It is copied into each container
// before the container starts.
//
// Its JSON is a part of the hash of the service. The content is not in this JSON:
// Digest stands for it.
type File struct {
	Path     string
	Data     []byte `json:"-"`
	Digest   digest.Digest
	UID, GID int
	Mode     os.FileMode
}
