package installer

import (
	"maps"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
)

const unsupported = "not supported"

// Validate returns an error that lists what no Deployer of gill can do in the
// project.
func (p *Project) Validate() error {
	problems := NewProblems()
	problems.WithPath("models").AddErrorIf(len(p.Compose.Models) > 0, unsupported)

	for _, serviceName := range slices.Sorted(maps.Keys(p.Compose.Services)) {
		serviceConfig := p.Compose.Services[serviceName]
		serviceProblems := problems.WithPath("services", serviceName)

		serviceProblems.WithPath("image").AddErrorIf(serviceConfig.Image == "", "required: nemo deploys images, it does not build them")
		serviceProblems.WithPath("build").AddErrorIf(serviceConfig.Build != nil, "not supported: nemo deploys images, it does not build them")
		serviceProblems.WithPath("develop").AddErrorIf(serviceConfig.Develop != nil, unsupported)
		serviceProblems.WithPath("provider").AddErrorIf(serviceConfig.Provider != nil, unsupported)
		serviceProblems.WithPath("models").AddErrorIf(len(serviceConfig.Models) > 0, unsupported)
		serviceProblems.WithPath("pre_start").AddErrorIf(len(serviceConfig.PreStart) > 0, unsupported)
		serviceProblems.WithPath("post_start").AddErrorIf(len(serviceConfig.PostStart) > 0, unsupported)
		serviceProblems.WithPath("pre_stop").AddErrorIf(len(serviceConfig.PreStop) > 0, unsupported)

		for _, dependencyName := range slices.Sorted(maps.Keys(serviceConfig.DependsOn)) {
			dependency := serviceConfig.DependsOn[dependencyName]
			dependencyProblems := serviceProblems.WithPath("depends_on", dependencyName)

			neededService, declared := p.Compose.Services[dependencyName]
			if !declared {
				dependencyProblems.AddError("service is not declared")
				continue
			}

			dependencyProblems.AddErrorIf(
				dependency.Condition == types.ServiceConditionHealthy &&
					(neededService.HealthCheck == nil || neededService.HealthCheck.Disable),
				"service_healthy needs a healthcheck on "+dependencyName,
			)

			dependencyProblems.AddErrorIf(
				dependency.Condition == types.ServiceConditionCompletedSuccessfully && !IsJob(neededService),
				"service_completed_successfully needs a job: give "+dependencyName+" deploy.mode: replicated-job",
			)

			dependencyProblems.WithPath("restart").AddErrorIf(
				dependency.Restart && !isImplicitDependency(serviceConfig, dependencyName),
				unsupported,
			)
		}
	}
	return problems.Err()
}

// IsJob reports whether a service is a job: a service that ends, and that runs
// again at every install.
func IsJob(serviceConfig types.ServiceConfig) bool {
	return serviceConfig.Deploy != nil && strings.HasSuffix(serviceConfig.Deploy.Mode, "-job")
}

// isImplicitDependency reports whether the loader of compose added a dependency
// itself, for a link or for a namespace that the service shares. The validation
// of each Deployer handles links and shared namespaces.
func isImplicitDependency(serviceConfig types.ServiceConfig, dependencyName string) bool {
	for _, link := range serviceConfig.Links {
		linkedService, _, _ := strings.Cut(link, ":")
		if linkedService == dependencyName {
			return true
		}
	}
	sharedNamespaces := []string{
		serviceConfig.NetworkMode,
		serviceConfig.Ipc,
		serviceConfig.Pid,
		serviceConfig.Uts,
		serviceConfig.Cgroup,
	}
	return slices.Contains(sharedNamespaces, types.ServicePrefix+dependencyName)
}
