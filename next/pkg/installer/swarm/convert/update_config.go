package convert

import (
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/swarm"
)

// convertUpdateConfig converts deploy.update_config or deploy.rollback_config.
// composeConfig is nil if the bundle gives none.
//
// If a task fails, the update continues, unless the bundle says otherwise. The
// default of Swarm is to pause: the update then stops for good, even if the task
// failed only once and Swarm restarted it. It happens without any fault of the
// bundle, because Swarm itself cancels some tasks that it is about to start.
func convertUpdateConfig(composeConfig *types.UpdateConfig) *swarm.UpdateConfig {
	if composeConfig == nil {
		composeConfig = &types.UpdateConfig{}
	}
	parallelism := uint64(1)
	if composeConfig.Parallelism != nil {
		parallelism = *composeConfig.Parallelism
	}
	failureAction := swarm.UpdateFailureActionContinue
	if composeConfig.FailureAction != "" {
		failureAction = swarm.FailureAction(composeConfig.FailureAction)
	}
	return &swarm.UpdateConfig{
		Parallelism:     parallelism,
		Delay:           time.Duration(composeConfig.Delay),
		FailureAction:   failureAction,
		Monitor:         time.Duration(composeConfig.Monitor),
		MaxFailureRatio: composeConfig.MaxFailureRatio,
		Order:           swarm.UpdateOrder(composeConfig.Order),
	}
}
