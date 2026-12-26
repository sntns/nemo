package docker

import (
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"
)

// Healthcheck converts the healthcheck of a compose service. It returns nil if
// the service has none: the container then has that of its image.
func Healthcheck(composeHealthcheck *types.HealthCheckConfig) *container.HealthConfig {
	if composeHealthcheck == nil {
		return nil
	}
	if composeHealthcheck.Disable {
		return &container.HealthConfig{Test: []string{"NONE"}}
	}

	healthConfig := &container.HealthConfig{Test: composeHealthcheck.Test}
	if composeHealthcheck.Timeout != nil {
		healthConfig.Timeout = time.Duration(*composeHealthcheck.Timeout)
	}
	if composeHealthcheck.Interval != nil {
		healthConfig.Interval = time.Duration(*composeHealthcheck.Interval)
	}
	if composeHealthcheck.StartPeriod != nil {
		healthConfig.StartPeriod = time.Duration(*composeHealthcheck.StartPeriod)
	}
	if composeHealthcheck.Retries != nil {
		healthConfig.Retries = int(*composeHealthcheck.Retries)
	}
	return healthConfig
}
