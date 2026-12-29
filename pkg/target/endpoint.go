// Package target has the types that describe a target: its identity, how to
// reach it, and what is on it. The engine, the drivers and the orchestrators
// share them.
package target

import (
	"cmp"
	"strings"
)

// Identity identifies a target by an ID that never changes: that of a Swarm
// cluster, of a Docker engine, or of the namespace kube-system of a Kubernetes
// cluster.
type Identity struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// IsZero reports whether the identity is empty.
func (identity Identity) IsZero() bool { return identity == Identity{} }

// String returns the kind and the ID, such as "swarm k2x9".
func (identity Identity) String() string {
	return strings.TrimSpace(identity.Kind + " " + identity.ID)
}

// ParseIdentity parses the text that Identity.String returns.
func ParseIdentity(text string) Identity {
	kind, id, _ := strings.Cut(text, " ")
	return Identity{Kind: kind, ID: id}
}

// Capabilities is what is true of every target of an orchestrator.
type Capabilities struct {
	// HasDocker is true if the target has a Docker. The plan refuses a bundle
	// that requires io.cnab.docker on a target without a Docker.
	HasDocker bool
}

// Endpoint is what is needed to reach a Docker: an address or a docker context.
// The TLS files are in PEM.
type Endpoint struct {
	Host    string
	Context string
	Socket  string
	CA      []byte
	Cert    []byte
	Key     []byte
	// SkipTLSVerify is the option skip-tls-verify of a docker context.
	SkipTLSVerify bool
}

// String returns the address or the context. It does not show the TLS files.
func (endpoint Endpoint) String() string {
	if endpoint.Context != "" {
		return "context " + endpoint.Context
	}
	return endpoint.Host
}

// GoString does not show the TLS files either.
func (endpoint Endpoint) GoString() string { return "target.Endpoint{" + endpoint.String() + "}" }

// Address is the host or the context of a target, for a person. nemo never connects to
// an address that it reads in the records.
type Address struct {
	Host string `json:"host,omitempty"`
	// Context is a docker context, or a context of a kubeconfig.
	Context string `json:"context,omitempty"`
}

// IsZero reports whether the address is empty.
func (address Address) IsZero() bool { return address == Address{} }

// String returns the host or the context, such as "ssh://vm1" or "context prod".
func (address Address) String() string {
	if address.Context != "" {
		return "context " + address.Context
	}
	return address.Host
}

// Access is what an installer needs to reach the target. There are two ways: an
// address, which works from anywhere, and a socket, which only works on the
// target itself. An orchestrator gives the ways that its target has. A driver
// uses one that works from the place where it runs the installer.
type Access struct {
	// Environment and Files have the address and what goes with it: DOCKER_HOST
	// and the TLS files, or a kubeconfig. They are empty if the target can only
	// be reached by its socket.
	Environment map[string]string
	Files       map[string][]byte
	// Secrets has the parts of Environment and Files that are secret. nemo
	// hides them in what the installer prints.
	Secrets [][]byte
	// Socket is the path of the socket of Docker on the target. It is empty if
	// the target has no Docker.
	Socket string
}

// String only shows the socket, because the rest may be secret.
func (access Access) String() string { return "target.Access{" + access.Socket + "}" }

// GoString only shows the socket too.
func (access Access) GoString() string { return access.String() }

// DockerSocket is the default path of the socket of Docker.
const DockerSocket = "/var/run/docker.sock"

// CertificatesPath is the folder of the TLS files in the container of an
// installer.
const CertificatesPath = "/cnab/app/target"

// NewDockerAccess returns the Access to a Docker. It has an address only for a
// tcp:// host. The TLS files that the endpoint does not have are empty files.
func NewDockerAccess(endpoint Endpoint) Access {
	access := Access{Socket: cmp.Or(endpoint.Socket, DockerSocket)}
	if !strings.HasPrefix(endpoint.Host, "tcp://") {
		return access
	}
	access.Environment = map[string]string{"DOCKER_HOST": endpoint.Host}
	hasTLS := len(endpoint.CA) > 0 || len(endpoint.Cert) > 0 || len(endpoint.Key) > 0
	if !hasTLS {
		return access
	}
	access.Environment["DOCKER_CERT_PATH"] = CertificatesPath
	if !endpoint.SkipTLSVerify {
		access.Environment["DOCKER_TLS_VERIFY"] = "1"
	}
	access.Files = map[string][]byte{
		CertificatesPath + "/ca.pem":   endpoint.CA,
		CertificatesPath + "/cert.pem": endpoint.Cert,
		CertificatesPath + "/key.pem":  endpoint.Key,
	}
	access.Secrets = [][]byte{endpoint.Key}
	return access
}
