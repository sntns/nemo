package engine

import (
	"path/filepath"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
)

const (
	recordsOriginCaller   = "caller"
	recordsOriginManifest = "manifest"
	recordsOriginHome     = "NEMO_HOME"
)

// RecordsInfo says where the records of a stack are.
type RecordsInfo struct {
	Location string `json:"location"`
	// Origin is where Location comes from: the manifest, NEMO_HOME or the caller.
	Origin string `json:"origin"`
}

// openRecords opens the records of a stack. They are those of the caller, or else in the
// place that the manifest gives, or else in the home.
func (e *Engine) openRecords(stack Stack) (records.Store, RecordsInfo, error) {
	stackName := stack.name()
	if err := manifest.ValidateStackName(stackName); err != nil {
		return nil, RecordsInfo{}, err
	}
	if stack.Manifest != nil && stack.Name != "" && stack.Name != stack.Manifest.Name {
		return nil, RecordsInfo{}, errdefs.Errorf(errdefs.ErrInvalid, "stack name %s is not the one of the manifest, %s", stack.Name, stack.Manifest.Name)
	}

	if stack.Records != nil {
		recordsInfo := RecordsInfo{
			Location: stack.Records.Describe(),
			Origin:   recordsOriginCaller,
		}
		return stack.Records, recordsInfo, nil
	}

	if stack.Manifest != nil && stack.Manifest.Records != "" {
		location, err := records.ParseLocation(stack.Manifest.RecordsLocation())
		if err != nil {
			return nil, RecordsInfo{}, err
		}
		openedStore, err := e.plugins.Records.Open(location.WithStackName(stackName))
		if err != nil {
			return nil, RecordsInfo{}, err
		}
		recordsInfo := RecordsInfo{
			Location: openedStore.Describe(),
			Origin:   recordsOriginManifest,
		}
		return openedStore, recordsInfo, nil
	}

	if e.home != "" {
		openedStore, err := e.plugins.Records.Open(records.Location{
			Scheme: "file",
			Path:   filepath.Join(e.home, stackName, "records"),
		})
		if err != nil {
			return nil, RecordsInfo{}, err
		}
		recordsInfo := RecordsInfo{
			Location: openedStore.Describe(),
			Origin:   recordsOriginHome,
		}
		return openedStore, recordsInfo, nil
	}

	return nil, RecordsInfo{}, errdefs.Errorf(errdefs.ErrInvalid, "%s: no location for the records: the manifest does not give one, and nemo has no folder for the records of such stacks (NEMO_HOME)", stackName)
}
