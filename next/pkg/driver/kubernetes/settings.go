package kubernetes

import (
	"encoding/json"
	"time"

	"github.com/sntns/nemo/next/internal/kubeconfig"
)

// The defaults of the settings.
const (
	DefaultTTL         = time.Hour
	DefaultGracePeriod = 30 * time.Second
	DefaultGillImage   = "ghcr.io/sntns/gill"
)

// Settings is the block installer.kubernetes of a manifest.
type Settings struct {
	kubeconfig.Settings
	Namespace string `json:"namespace"`
	// TTL is the time that the cluster keeps a Job after its end, so that nemo
	// can still read how it ended. The default is the deadline of the Job, or
	// DefaultTTL if it has none.
	TTL Duration `json:"ttl,omitempty"`
	// GracePeriod is the time that an installer has to end when nemo stops it.
	GracePeriod Duration `json:"gracePeriod,omitempty"`
	// GillImage is the image of gill, for a bundle that nemo did not build.
	GillImage string `json:"gillImage,omitempty"`
}

// Duration is a duration written as in Go, such as 1h or 168h.
type Duration time.Duration

// UnmarshalJSON parses the text of a duration.
func (d *Duration) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	duration, err := time.ParseDuration(text)
	if err != nil {
		return err
	}
	*d = Duration(duration)
	return nil
}
