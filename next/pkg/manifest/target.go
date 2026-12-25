package manifest

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/sntns/nemo/next/pkg/target"
)

// Target is the target of the stack and how to reach it. It is never saved in the
// records.
type Target struct {
	// Orchestrator is the name of the orchestrator, which deploys the bundles
	// that nemo built. A stack needs a target only for these bundles, and for
	// the bundles that require a Docker.
	Orchestrator string `json:"orchestrator,omitempty"`
	// Host is the address of the Docker of the target, such as tcp://vm1:2376.
	// Without Host and Context, it is the Docker that the docker command uses.
	Host string `json:"host,omitempty"`
	// Context is the name of a docker context. It is used instead of Host, never
	// with it.
	Context string `json:"context,omitempty"`
	TLS     *TLS   `json:"tls,omitempty"`
	// Socket is the path of the Docker socket on the target, for the installers
	// that use it. The orchestrator has a default.
	Socket string `json:"socket,omitempty"`
	// Images is registry or load: the target pulls the images from their
	// registry, which is the default, or nemo loads them into the target.
	Images string `json:"images,omitempty"`
	// Volumes has the volume types of the target, by name. A bundle selects one
	// with x-nemo-volume.
	Volumes map[string]target.VolumeType `json:"volumes,omitempty"`
	// Settings has the block of the orchestrator, target.<orchestrator>. The
	// orchestrator decodes it.
	Settings map[string]json.RawMessage `json:"-"`
}

// TLS has the sources of the TLS files, in PEM, for a Host at a tcp:// address.
// If there is no CA, the CAs of the system are used.
type TLS struct {
	CA   *Source `json:"ca,omitempty"`
	Cert *Source `json:"cert,omitempty"`
	Key  *Source `json:"key,omitempty"`
}

// targetKeys has the keys of Target. Any other key is the block of an
// orchestrator. Add each new field of Target here.
var targetKeys = []string{
	"orchestrator",
	"host",
	"context",
	"tls",
	"socket",
	"images",
	"volumes",
}

// targetFields is Target without its methods. With them, MarshalJSON would call
// itself.
type targetFields Target

// MarshalJSON writes the block of the orchestrator next to the keys of the
// target.
func (t Target) MarshalJSON() ([]byte, error) {
	data, err := json.Marshal(targetFields(t))
	if err != nil {
		return nil, err
	}
	if len(t.Settings) == 0 {
		return data, nil
	}

	var document map[string]json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	for name, settings := range t.Settings {
		document[name] = settings
	}
	return json.Marshal(document)
}

// UnmarshalJSON reads every key that is not in targetKeys as the block of an
// orchestrator. Validate checks that the orchestrator is the selected one.
func (t *Target) UnmarshalJSON(data []byte) error {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		return err
	}
	targetDocument := map[string]json.RawMessage{}
	settings := map[string]json.RawMessage{}
	for key, value := range document {
		if slices.Contains(targetKeys, key) {
			targetDocument[key] = value
		} else {
			settings[key] = value
		}
	}

	targetData, err := json.Marshal(targetDocument)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(targetData))
	decoder.DisallowUnknownFields()
	var fields targetFields
	if err := decoder.Decode(&fields); err != nil {
		return err
	}

	*t = Target(fields)
	if len(settings) > 0 {
		t.Settings = settings
	}
	return nil
}
