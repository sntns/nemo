package cnab

// DockerExtension says that the installer needs the Docker of its host. Every
// bundle that nemo builds requires it. Porter runs such a bundle only with
// --allow-docker-host-access.
var DockerExtension = Extension[Docker]{
	Key:       "io.cnab.docker",
	Shorthand: "docker",
	Schema:    "io.cnab.docker.schema.json",
}

// Docker is the content of DockerExtension.
type Docker struct {
	// Privileged is true if the container of the installer runs with
	// --privileged.
	Privileged bool `json:"privileged,omitempty"`
}
