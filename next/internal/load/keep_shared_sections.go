package load

import (
	"strconv"

	"github.com/compose-spec/compose-go/v2/template"
	"go.yaml.in/yaml/v3"

	"github.com/sntns/nemo/next/internal/composefile"
)

// keepSharedSections returns a compose document with its networks and its volumes
// and, of its services, only what keepSharedServiceKeys keeps. The rest may hold
// values that nemo does not have yet. MapValues removes a key if the function returns nil.
//
// It writes in hasUnknownReplicas, by service, whether the number of containers that the
// document gives is not known.
func (request RenderRequest) keepSharedSections(document composeDocument, hasUnknownReplicas map[string]bool) *yaml.Node {
	return composefile.MapValues(document.root, func(sectionName string, section *yaml.Node) *yaml.Node {
		switch sectionName {
		case "networks", "volumes":
			return section
		case "services":
			return composefile.MapValues(section, func(serviceName string, service *yaml.Node) *yaml.Node {
				if service.Tag == "!reset" {
					return service
				}
				sharedService := request.keepSharedServiceKeys(serviceName, service, hasUnknownReplicas)
				if document.isOverride {
					return sharedService
				}
				// compose refuses a service that has no image. Any name will do.
				sharedService.Kind = yaml.MappingNode
				sharedService.Tag = "!!map"
				sharedService.Content = append(sharedService.Content,
					&yaml.Node{Kind: yaml.ScalarNode, Value: "image"},
					&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: serviceName},
				)
				return sharedService
			})
		}
		return nil
	})
}

// keepSharedServiceKeys returns a service with the networks that it is on, whether it
// runs, and how many containers it has. It writes in hasUnknownReplicas, as
// keepSharedSections says.
func (request RenderRequest) keepSharedServiceKeys(serviceName string, service *yaml.Node, hasUnknownReplicas map[string]bool) *yaml.Node {
	return composefile.MapValues(service, func(key string, value *yaml.Node) *yaml.Node {
		switch key {
		case "network_mode", "profiles":
			return value
		case "extends":
			// A bundle has no other file.
			if composefile.FindValue(value, "file") != nil {
				return nil
			}
			return value
		case "networks":
			if value.Kind != yaml.MappingNode {
				return value
			}
			return composefile.MapValues(value, func(_ string, serviceNetwork *yaml.Node) *yaml.Node {
				if serviceNetwork.Tag == "!reset" {
					return serviceNetwork
				}
				return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
			})
		case "scale":
			replicas := request.resolveReplicas(value)
			hasUnknownReplicas[serviceName] = replicas == nil
			return replicas
		case "deploy":
			return composefile.MapValues(value, func(deployKey string, deployValue *yaml.Node) *yaml.Node {
				switch deployKey {
				case "mode":
					return deployValue
				case "replicas":
					replicas := request.resolveReplicas(deployValue)
					hasUnknownReplicas[serviceName] = replicas == nil
					return replicas
				}
				return nil
			})
		}
		return nil
	})
}

// resolveReplicas returns a number of containers with its variables replaced. It
// returns nil if the value of one of them is not known, or if the result is no
// number.
func (request RenderRequest) resolveReplicas(replicas *yaml.Node) *yaml.Node {
	if replicas.Tag == "!reset" {
		return replicas
	}
	hasUnknownVariable := false
	text, err := template.Substitute(replicas.Value, func(variable string) (string, bool) {
		value, isKnown := request.LookupVariable(variable)
		if !isKnown {
			hasUnknownVariable = true
		}
		return value, true
	})
	if err != nil || hasUnknownVariable {
		return nil
	}
	number, err := strconv.Atoi(text)
	if err != nil {
		return nil
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(number)}
}
