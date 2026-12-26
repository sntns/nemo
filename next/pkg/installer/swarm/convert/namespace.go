package convert

import "github.com/sntns/nemo/next/pkg/labels"

// NamespaceLabel is the label of docker stack deploy. With it, docker stack ps and
// docker stack rm see what gill created.
const NamespaceLabel = "com.docker.stack.namespace"

// Namespace is the stack that the names of the services start with.
type Namespace struct {
	name string
}

// NewNamespace returns the Namespace of a stack.
func NewNamespace(name string) Namespace {
	return Namespace{name: name}
}

// FormatServiceName returns the name of a service on the Swarm: shop_web for the service web
// of the stack shop.
func (namespace Namespace) FormatServiceName(name string) string {
	return namespace.name + "_" + name
}

// AddNamespaceLabel returns these labels and NamespaceLabel. It does not change
// the map that it is given.
func AddNamespaceLabel(namespace Namespace, givenLabels map[string]string) map[string]string {
	return labels.Merge(givenLabels, map[string]string{NamespaceLabel: namespace.name})
}
