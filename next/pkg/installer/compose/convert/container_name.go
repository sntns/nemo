package convert

import "fmt"

// ContainerName returns the name of a container of a service. It is the one that
// docker compose gives. number starts at 1.
func ContainerName(projectName, serviceName string, number int) string {
	return fmt.Sprintf("%s-%s-%d", projectName, serviceName, number)
}
