// Package builtins lists the plugins of nemo: the drivers, the orchestrators,
// the records stores, the readers of bundles and of secrets, and the checks of gill. To
// add one, create its package and add a line here. A front end gives Plugins to
// engine.New. Another program may give its own list.
package builtins

import (
	"github.com/sntns/nemo/next/pkg/bundle/oci"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/docker"
	"github.com/sntns/nemo/next/pkg/driver/kubernetes"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/installer"
	composeinstaller "github.com/sntns/nemo/next/pkg/installer/compose"
	swarminstaller "github.com/sntns/nemo/next/pkg/installer/swarm"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/compose"
	kubernetesorchestrator "github.com/sntns/nemo/next/pkg/orchestrator/kubernetes"
	"github.com/sntns/nemo/next/pkg/orchestrator/swarm"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/file"
	"github.com/sntns/nemo/next/pkg/records/s3"
	"github.com/sntns/nemo/next/pkg/source"
)

// Plugins returns the plugins of nemo.
func Plugins() engine.Plugins {
	return engine.Plugins{
		Drivers: driver.Factories{
			docker.Name:     docker.Open,
			kubernetes.Name: kubernetes.Open,
		},
		Orchestrators: orchestrator.Factories{
			compose.Name:                compose.Open,
			swarm.Name:                  swarm.Open,
			kubernetesorchestrator.Name: kubernetesorchestrator.Open,
		},
		Records: records.StoreFactories{
			file.Scheme: file.Open,
			s3.Scheme:   s3.Open,
		},
		Bundles:    oci.Open,
		ValueStore: &source.HostStore{},
		ProjectValidators: installer.ProjectValidators{
			composeinstaller.Name: composeinstaller.Validate,
			swarminstaller.Name:   swarminstaller.Validate,
		},
	}
}
