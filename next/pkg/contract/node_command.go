package contract

// The commands of gill node. nemo only reaches the managers of a Swarm, so it
// runs gill on each node, with the socket of the Docker of that node. The
// arguments are "node", one of these commands, the stack and, to remove
// something, its name. gill prints a NodeResponse.
const (
	// GillBinary is the path of gill in its own image.
	GillBinary = "/gill"
	// NodeCommand is the first argument.
	NodeCommand = "node"
	// NodeListVolumesCommand lists the volumes of a stack.
	NodeListVolumesCommand = "volumes"
	// NodeRemoveVolumeCommand removes a volume of a stack.
	NodeRemoveVolumeCommand = "remove-volume"
	// NodeRemoveImageCommand removes an image.
	NodeRemoveImageCommand = "remove-image"
	// NodeIDEnv is the environment variable that has the ID of the node. gill
	// returns it in NodeResponse.NodeID.
	NodeIDEnv = "NEMO_NODE"
)

// NodeResponse is the line that gill node prints, in JSON.
type NodeResponse struct {
	NodeID string `json:"nodeId"`
	// Volumes has the volumes of the stack. The value for a volume is the
	// installation whose installer created it, or an empty string.
	Volumes map[string]string `json:"volumes,omitempty"`
	// ErrorCode and Error are empty if the command succeeded.
	ErrorCode NodeErrorCode `json:"errorCode,omitempty"`
	Error     string        `json:"error,omitempty"`
}

// NodeErrorCode is the kind of the error of a command of gill node.
type NodeErrorCode string

const (
	// NodeErrorInUse means that a container uses the volume or the image.
	NodeErrorInUse NodeErrorCode = "in use"
	// NodeErrorNotOwned means that the volume does not belong to the stack.
	NodeErrorNotOwned NodeErrorCode = "not the stack's"
	// NodeErrorFailed is for any other error.
	NodeErrorFailed NodeErrorCode = "failed"
)
