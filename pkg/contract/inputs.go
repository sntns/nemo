package contract

// The Kubernetes driver writes the files of an installer in Secrets, with these
// entries. gill prepare reads them, in a container that runs before the
// installer. A Secret is limited to 1 MiB, so a file may be in several Secrets.
const (
	// IndexEntry is the InputsIndex, in the first Secret.
	IndexEntry = "index"
	// RunKeyEntry is the key of the run, in the first Secret. It seals the outputs.
	// gill prepare copies it to RunKeyPath.
	RunKeyEntry = "key"
	// GillPath is the path of gill in the container of the installer. gill
	// prepare writes it there.
	GillPath = "/nemo/bin/gill"
)

// InputsIndex describes how to put the files of a run together. The key is the
// path of the file in the container of the installer.
type InputsIndex struct {
	Files map[string]InputFile `json:"files"`
}

// InputFile is a file of a run. It has one chunk or several.
type InputFile struct {
	// PreparedPath is the path where gill prepare writes the file, relative to
	// its work folder.
	PreparedPath string       `json:"preparedPath"`
	Chunks       []InputChunk `json:"chunks"`
}

// InputChunk is a part of a file. It is one entry of a Secret.
type InputChunk struct {
	Secret string `json:"secret"`
	Key    string `json:"key"`
}
