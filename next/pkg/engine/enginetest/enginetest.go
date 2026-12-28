// Package enginetest has what the tests of a front end need to run the engine without
// Docker: a registry of bundles in memory, and a fake of each kind of plugin. A test can
// then run a whole command, or a resource of the provider.
package enginetest

import (
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/compose"
	"github.com/sntns/nemo/next/pkg/installer/swarm"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/file"
	"github.com/sntns/nemo/next/pkg/source"
)

// Plugins returns the fakes as plugins of the engine. A manifest finds the driver under
// the names docker and kubernetes, and the target under compose, swarm and
// orchestratorNames. The records are in folders. When a bundle that nemo built is
// installed, the target has a service on the network of the stack.
func Plugins(bundleSource bundle.Source, fakeDriver *drivertest.FakeDriver, fakeTarget *orchestratortest.FakeTarget, orchestratorNames ...string) engine.Plugins {
	fakeDriver.SetDeployFunc(func(operation driver.Operation) {
		if operation.Access == nil {
			return
		}
		if operation.Action == "uninstall" {
			fakeTarget.UninstallInstallation(operation.Stack, operation.Installation)
			return
		}
		fakeTarget.DeployInstallation(operation.Stack, operation.Installation)
	})
	orchestrators := orchestrator.Factories{
		"compose": fakeTarget.Open,
		"swarm":   fakeTarget.Open,
	}
	for _, orchestratorName := range orchestratorNames {
		orchestrators[orchestratorName] = fakeTarget.Open
	}
	return engine.Plugins{
		Drivers: driver.Factories{
			"docker":     fakeDriver.Open,
			"kubernetes": fakeDriver.Open,
		},
		Orchestrators: orchestrators,
		Records:       records.StoreFactories{file.Scheme: file.Open},
		Bundles:       bundle.NewStaticFactory(bundleSource),
		ValueStore:    &source.HostStore{},
		ProjectValidators: installer.ProjectValidators{
			compose.Name: compose.Validate,
			swarm.Name:   swarm.Validate,
		},
	}
}
