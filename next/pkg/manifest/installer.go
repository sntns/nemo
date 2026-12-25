package manifest

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/sntns/nemo/next/pkg/target"
)

// DefaultDeadline is the time that an installer may run if the manifest does
// not set it.
const DefaultDeadline = time.Hour

// Installer selects the driver that runs the installers. For example: {driver:
// kubernetes, deadline: 30m, kubernetes: {namespace: nemo}}.
type Installer struct {
	Driver string `json:"driver,omitempty"`
	// Deadline is the time that an installer may run. 0 means DefaultDeadline.
	// In the manifest it is a text such as 30m, which UnmarshalJSON parses.
	Deadline time.Duration `json:"deadline,omitempty"`
	// Settings has the block of each driver, by the name of the driver. The
	// driver decodes its own block.
	Settings map[string]json.RawMessage `json:"-"`
}

// installerKeys has the keys of Installer. Any other key is the block of a
// driver. Add each new field of Installer here.
var installerKeys = []string{
	"driver",
	"deadline",
}

// DriverName returns the name of the driver. The default is docker.
func (i Installer) DriverName() string {
	if i.Driver == "" {
		return target.DriverDocker
	}
	return i.Driver
}

// EffectiveDeadline returns the deadline, or DefaultDeadline if it is not set.
func (i Installer) EffectiveDeadline() time.Duration {
	if i.Deadline == 0 {
		return DefaultDeadline
	}
	return i.Deadline
}

// MarshalJSON writes the settings of each driver under the name of the driver.
func (i Installer) MarshalJSON() ([]byte, error) {
	document := map[string]any{}
	if i.Driver != "" {
		document["driver"] = i.Driver
	}
	if i.Deadline != 0 {
		document["deadline"] = i.Deadline.String()
	}
	for name, settings := range i.Settings {
		document[name] = settings
	}
	return json.Marshal(document)
}

// UnmarshalJSON reads every key except driver and deadline as the settings of a
// driver. Validate checks that the driver is the selected one.
func (i *Installer) UnmarshalJSON(data []byte) error {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		return err
	}
	*i = Installer{}

	if driver, ok := document["driver"]; ok {
		if err := json.Unmarshal(driver, &i.Driver); err != nil {
			return fmt.Errorf("driver: %w", err)
		}
		delete(document, "driver")
	}

	if deadline, ok := document["deadline"]; ok {
		var deadlineText string
		if err := json.Unmarshal(deadline, &deadlineText); err != nil {
			return fmt.Errorf("deadline: %s: %w", invalidDeadlineMessage, err)
		}
		// null is the same as a missing key.
		if string(deadline) != "null" {
			deadlineDuration, err := time.ParseDuration(deadlineText)
			if err != nil {
				return fmt.Errorf("deadline: %s: %w", invalidDeadlineMessage, err)
			}
			i.Deadline = deadlineDuration
		}
		delete(document, "deadline")
	}

	if len(document) > 0 {
		i.Settings = document
	}
	return nil
}
