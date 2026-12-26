package convert

// These are the labels of docker compose. With them, docker compose ls and
// docker compose ps show what gill created.
const (
	ProjectLabel    = "com.docker.compose.project"
	ServiceLabel    = "com.docker.compose.service"
	NumberLabel     = "com.docker.compose.container-number"
	OneoffLabel     = "com.docker.compose.oneoff"
	ConfigHashLabel = "com.docker.compose.config-hash"
	NetworkLabel    = "com.docker.compose.network"
	VolumeLabel     = "com.docker.compose.volume"
)
