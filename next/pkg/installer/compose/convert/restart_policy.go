package convert

import (
	"strconv"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"
)

// convertRestartPolicy converts the restart policy of a service. A compose
// document may give it in two places: restart, written on-failure:3, or
// deploy.restart_policy. As with docker compose, the first place wins.
func convertRestartPolicy(serviceConfig types.ServiceConfig) container.RestartPolicy {
	if serviceConfig.Restart != "" {
		name, retryCount, _ := strings.Cut(serviceConfig.Restart, ":")
		maximumRetryCount, _ := strconv.Atoi(retryCount) //nolint:errcheck // 0, which is no maximum, when none is given
		return container.RestartPolicy{
			Name:              container.RestartPolicyMode(name),
			MaximumRetryCount: maximumRetryCount,
		}
	}
	if serviceConfig.Deploy == nil || serviceConfig.Deploy.RestartPolicy == nil {
		return container.RestartPolicy{}
	}

	restartPolicy := serviceConfig.Deploy.RestartPolicy
	switch restartPolicy.Condition {
	case "any", "always":
		return container.RestartPolicy{Name: container.RestartPolicyAlways}
	case "none", "no":
		return container.RestartPolicy{Name: container.RestartPolicyDisabled}
	case "on-failure":
		maximumRetryCount := 0
		if restartPolicy.MaxAttempts != nil {
			maximumRetryCount = int(*restartPolicy.MaxAttempts)
		}
		return container.RestartPolicy{
			Name:              container.RestartPolicyOnFailure,
			MaximumRetryCount: maximumRetryCount,
		}
	default:
		// Without a condition, there is no restart. Docker returns an error for a
		// condition that it does not know.
		return container.RestartPolicy{Name: container.RestartPolicyMode(restartPolicy.Condition)}
	}
}
