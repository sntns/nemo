package convert

import "github.com/compose-spec/compose-go/v2/types"

// Condition is a state that the containers of a service must reach before the
// services that depend on it start.
type Condition string

const (
	Running   Condition = "running"
	Healthy   Condition = "healthy"
	Completed Condition = "completed"
)

// Conditions returns the state to wait for, by the name of the service. As with
// docker compose up --wait, a service must be healthy if it has a healthcheck,
// and running otherwise. The services that depend on it may ask for more: the
// most demanding one wins, Completed before Healthy before Running.
//
// The healthcheck of an image is not in the project: a service that has one gets
// Running. isConditionReached then waits for this healthcheck too.
func Conditions(project *types.Project) map[string]Condition {
	conditions := map[string]Condition{}
	for serviceName, serviceConfig := range project.Services {
		conditions[serviceName] = Running
		if serviceConfig.HealthCheck != nil && !serviceConfig.HealthCheck.Disable {
			conditions[serviceName] = Healthy
		}
	}
	for _, serviceConfig := range project.Services {
		for dependencyName, dependency := range serviceConfig.DependsOn {
			currentCondition, ok := conditions[dependencyName]
			if !ok {
				continue
			}
			if dependency.Condition == types.ServiceConditionCompletedSuccessfully {
				conditions[dependencyName] = Completed
			}
			if dependency.Condition == types.ServiceConditionHealthy && currentCondition == Running {
				conditions[dependencyName] = Healthy
			}
		}
	}
	return conditions
}
