package installer

import (
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/contract"
)

// Operation is the action that a CNAB runtime asks of an installer. It has what
// driver.Operation of cnab-go has, read from inside the container.
type Operation struct {
	Installation Installation
	Action       string
	Bundle       cnab.ExtendedBundle
	// Parameters are the parameters of the action. A value has the type of its
	// definition. It is the default if the runtime gave none.
	Parameters map[string]any
	// Credentials are the credentials that the runtime gave.
	Credentials map[string]string
	// Relocation gives, for each image of the bundle, the copy that the target
	// pulls. It is empty if the images were not copied.
	Relocation map[string]string
	// Settings has what nemo tells gill in addition to CNAB. They are
	// empty if gill runs without nemo.
	Settings contract.InstallerSettings

	container InvocationContainer
	// hasNoImage is true if nemo checks the operation before it runs: the files that the
	// image of the installer has cannot be read.
	hasNoImage bool
}

// Installation identifies the installation that the action is for. gill writes it
// in the labels of everything that it creates.
type Installation struct {
	Stack string
	// Name is the name of the installation in the manifest.
	Name   string
	Bundle string
	// Version and Revision are those of the last action that created or changed a
	// service. A service does not restart when only they change.
	Version  string
	Revision string
}

// InvocationContainer gives access to the environment and the files of the
// container that gill runs in.
type InvocationContainer struct {
	LookupEnv func(key string) (string, bool)
	// ReadFile reads a file by its absolute path. The error is fs.ErrNotExist if there
	// is no such file.
	ReadFile func(path string) ([]byte, error)
	// WriteFile writes an output. It creates the directory of the file.
	WriteFile func(path string, data []byte) error
}
