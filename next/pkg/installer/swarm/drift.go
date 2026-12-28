package swarm

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/swarm"

	"github.com/sntns/nemo/next/pkg/labels"
)

// findChangedField returns the name of the first field of a service that is not
// what gill wrote, such as image or replicas. It is empty if nothing changed. The
// hash label is not enough: docker service update changes a service and leaves
// the label.
//
// It works on copies of the two specs. It removes what may differ although nobody
// changed the service, and changes the expected spec as Swarm does when it saves
// one. What still differs was changed.
func findChangedField(specs installationSpecs, serviceName string, existingSpec swarm.ServiceSpec, networkIDs map[string]string) string {
	expectedSpec := copyServiceSpec(*specs.services[serviceName])
	existingSpec = copyServiceSpec(existingSpec)
	expectedContainer := expectedSpec.TaskTemplate.ContainerSpec
	existingContainer := existingSpec.TaskTemplate.ContainerSpec

	// Labels of the last run, and number of restarts
	for _, serviceSpec := range []*swarm.ServiceSpec{&expectedSpec, &existingSpec} {
		delete(serviceSpec.Labels, labels.Hash)
		delete(serviceSpec.Labels, labels.Revision)
		delete(serviceSpec.Labels, labels.Version)
		serviceSpec.TaskTemplate.ForceUpdate = 0
	}

	// Networks. gill gives their names, and Swarm keeps their IDs, in any order.
	for i, attachment := range expectedSpec.TaskTemplate.Networks {
		expectedSpec.TaskTemplate.Networks[i].Target = cmp.Or(networkIDs[attachment.Target], attachment.Target)
	}
	compareTargets := func(a, b swarm.NetworkAttachmentConfig) int {
		return strings.Compare(a.Target, b.Target)
	}
	slices.SortFunc(expectedSpec.TaskTemplate.Networks, compareTargets)
	slices.SortFunc(existingSpec.TaskTemplate.Networks, compareTargets)

	// Configs. Their names are enough, because a name has the hash of the content.
	// If the content is missing, the existing config may have any content.
	for _, configReference := range slices.Concat(expectedContainer.Configs, existingContainer.Configs) {
		configReference.ConfigID = ""
	}
	for i := range min(len(expectedContainer.Configs), len(existingContainer.Configs)) {
		expectedName := expectedContainer.Configs[i].ConfigName
		existingName := existingContainer.Configs[i].ConfigName
		if specs.configNamesWithoutHash[expectedName] && strings.HasPrefix(existingName, expectedName) {
			expectedContainer.Configs[i].ConfigName = existingName
		}
	}

	// Secrets, in the same way
	for _, secretReference := range slices.Concat(expectedContainer.Secrets, existingContainer.Secrets) {
		secretReference.SecretID = ""
	}
	for i := range min(len(expectedContainer.Secrets), len(existingContainer.Secrets)) {
		expectedName := expectedContainer.Secrets[i].SecretName
		existingName := existingContainer.Secrets[i].SecretName
		if specs.secretNamesWithoutHash[expectedName] && strings.HasPrefix(existingName, expectedName) {
			expectedContainer.Secrets[i].SecretName = existingName
		}
	}

	revertDockerDesktopChanges(existingContainer)
	applySwarmChanges(&expectedSpec)
	return findChangedValue("", convertToFields(expectedSpec), convertToFields(existingSpec))
}

func copyServiceSpec(serviceSpec swarm.ServiceSpec) swarm.ServiceSpec {
	content, err := json.Marshal(serviceSpec)
	if err != nil {
		panic(err) // impossible: Docker sends this type as JSON
	}
	var copiedSpec swarm.ServiceSpec
	if err := json.Unmarshal(content, &copiedSpec); err != nil {
		panic(err) // impossible: Docker sends this type as JSON
	}
	return copiedSpec
}

// applySwarmChanges changes a spec as Swarm does when it saves it. Swarm writes the
// default values, in small letters, and loses what its own format does not have.
func applySwarmChanges(serviceSpec *swarm.ServiceSpec) {
	one := uint64(1)

	// Mode
	if serviceSpec.Mode.Replicated != nil {
		serviceSpec.Mode.Replicated.Replicas = cmp.Or(serviceSpec.Mode.Replicated.Replicas, &one)
	}
	if serviceSpec.Mode.ReplicatedJob != nil {
		job := serviceSpec.Mode.ReplicatedJob
		job.MaxConcurrent = cmp.Or(job.MaxConcurrent, &one)
		job.TotalCompletions = cmp.Or(job.TotalCompletions, job.MaxConcurrent)
	}

	// Update and rollback
	if serviceSpec.UpdateConfig != nil {
		serviceSpec.UpdateConfig.Order = cmp.Or(serviceSpec.UpdateConfig.Order, swarm.UpdateOrderStopFirst)
	}
	if serviceSpec.RollbackConfig != nil {
		serviceSpec.RollbackConfig.Order = cmp.Or(serviceSpec.RollbackConfig.Order, swarm.UpdateOrderStopFirst)
	}

	// Ports
	if serviceSpec.EndpointSpec != nil {
		for i := range serviceSpec.EndpointSpec.Ports {
			port := &serviceSpec.EndpointSpec.Ports[i]
			port.Protocol = cmp.Or(network.IPProtocol(strings.ToLower(string(port.Protocol))), network.TCP)
			port.PublishMode = cmp.Or(swarm.PortConfigPublishMode(strings.ToLower(string(port.PublishMode))), swarm.PortConfigPublishModeIngress)
		}
	}

	// Tasks
	serviceSpec.TaskTemplate.Runtime = cmp.Or(serviceSpec.TaskTemplate.Runtime, swarm.RuntimeContainer)
	if serviceSpec.TaskTemplate.RestartPolicy != nil {
		restartPolicy := serviceSpec.TaskTemplate.RestartPolicy
		restartPolicy.Condition = cmp.Or(restartPolicy.Condition, swarm.RestartPolicyConditionAny)
	}

	// Containers
	containerSpec := serviceSpec.TaskTemplate.ContainerSpec
	switch {
	case containerSpec.Isolation.IsHyperV():
		containerSpec.Isolation = container.IsolationHyperV
	case containerSpec.Isolation.IsProcess():
		containerSpec.Isolation = container.IsolationProcess
	default:
		containerSpec.Isolation = container.IsolationDefault
	}
	for i := range containerSpec.Mounts {
		serviceMount := &containerSpec.Mounts[i]
		serviceMount.Consistency = ""
		if serviceMount.BindOptions != nil {
			serviceMount.BindOptions.Propagation = mount.Propagation(strings.ToLower(string(serviceMount.BindOptions.Propagation)))
		}
	}
}

// revertDockerDesktopChanges removes what Docker Desktop writes in a service. It
// replaces the path of a bind mount with the one of its virtual machine, and
// keeps the path that it received in a label.
func revertDockerDesktopChanges(containerSpec *swarm.ContainerSpec) {
	for i := range containerSpec.Mounts {
		source, isReplaced := containerSpec.Labels[fmt.Sprintf("desktop.docker.io/mounts/%d/Source", i)]
		if isReplaced {
			containerSpec.Mounts[i].Source = source
		}
	}
	maps.DeleteFunc(containerSpec.Labels, func(name, _ string) bool {
		return strings.HasPrefix(name, "desktop.docker.io/")
	})
}

// convertToFields returns the JSON fields of a spec, without the empty ones.
func convertToFields(serviceSpec swarm.ServiceSpec) any {
	content, err := json.Marshal(serviceSpec)
	if err != nil {
		panic(err) // impossible: Docker sends this type as JSON
	}
	var fields map[string]any
	if err := json.Unmarshal(content, &fields); err != nil {
		panic(err) // impossible: Docker sends this type as JSON
	}
	return removeEmptyValues(fields)
}

// removeEmptyValues removes the empty values inside a value. It returns nil if
// nothing remains.
func removeEmptyValues(value any) any {
	switch value := value.(type) {
	case map[string]any:
		for key, item := range value {
			value[key] = removeEmptyValues(item)
			if value[key] == nil {
				delete(value, key)
			}
		}
		if len(value) == 0 {
			return nil
		}
	case []any:
		// An empty item stays in the list, so that the others keep their place.
		for i, item := range value {
			value[i] = removeEmptyValues(item)
		}
		if len(value) == 0 {
			return nil
		}
	case string:
		if value == "" {
			return nil
		}
	case float64:
		if value == 0 {
			return nil
		}
	case bool:
		if !value {
			return nil
		}
	}
	return value
}

// findChangedValue compares a value of the expected spec with that of the
// existing one. It returns the name of the first field that differs, or an empty
// string. fieldName is the name of the field that has the two values.
func findChangedValue(fieldName string, expectedValue, existingValue any) string {
	expectedFields, isExpectedObject := expectedValue.(map[string]any)
	existingFields, isExistingObject := existingValue.(map[string]any)

	// A person needs to know that the labels changed, not the name of one label.
	if fieldName == "labels" {
		if reflect.DeepEqual(expectedValue, existingValue) {
			return ""
		}
		return fieldName
	}

	// A text, a number or a list, on both sides
	if !isExpectedObject && !isExistingObject {
		if reflect.DeepEqual(expectedValue, existingValue) {
			return ""
		}
		return fieldName
	}

	// An object on both sides, or on one side only: the other one is then missing,
	// which is the same as an object without any field.
	allFields := map[string]any{}
	maps.Copy(allFields, expectedFields)
	maps.Copy(allFields, existingFields)
	for _, key := range slices.Sorted(maps.Keys(allFields)) {
		changedField := findChangedValue(strings.ToLower(key), expectedFields[key], existingFields[key])
		if changedField != "" {
			return changedField
		}
	}
	return ""
}
