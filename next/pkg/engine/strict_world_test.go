package engine

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
)

// partialDeployment is what the target has after an install that failed.
const partialDeployment = "half"

const strictBundleJSON = `{
  "definitions": {
    "text": {"type": "string"}
  },
  "parameters": {
    "size": {
      "definition": "text",
      "destination": {"env": "SIZE"}
    }
  },
  "outputs": {
    "url": {
      "definition": "text",
      "path": "/cnab/app/outputs/url",
      "applyTo": ["install", "upgrade"]
    }
  }
}`

// strictDependentBundleJSON takes the output url of the bundle whose name replaces %s.
const strictDependentBundleJSON = `{
  "definitions": {
    "text": {"type": "string"}
  },
  "parameters": {
    "size": {
      "definition": "text",
      "destination": {"env": "SIZE"}
    },
    "up": {
      "definition": "text",
      "destination": {"env": "UP"},
      "applyTo": ["install", "upgrade"]
    }
  },
  "outputs": {
    "url": {
      "definition": "text",
      "path": "/cnab/app/outputs/url",
      "applyTo": ["install", "upgrade"]
    }
  },
  "custom": {
    "io.cnab.dependencies": {
      "requires": {
        "it": {"bundle": "registry.example.com/shop/%s"}
      }
    },
    "io.cnab.parameter-sources": {
      "up": {
        "priority": ["dependencies.output"],
        "sources": {
          "dependencies.output": {"dependency": "it", "name": "url"}
        }
      }
    }
  }
}`

// strictWorld has four bundles, in versions 1.0.0 and 2.0.0: b takes an output of a, c
// one of b, and d one of a. As those of Helm, their installers refuse to install what is
// deployed, and to upgrade or uninstall what is not. nemo built a and d.
type strictWorld struct {
	*fakeWorld
	mu sync.Mutex
	// deployed is what the installers put on the target, by installation: its version and
	// its size, or partlyDeployed.
	deployed map[string]string
	// givenURLs are the last outputs that the installers gave, by installation.
	givenURLs map[string]string
	// failingInstallation is the one whose installers fail; empty for none.
	failingInstallation string
	// installerActions are what the installers did, in order.
	installerActions []string
	// wrongActions are those that nemo should not have run: it did not know the state
	// of the target, or it gave the installer an old output.
	wrongActions []string
}

func newStrictWorld(t *testing.T) *strictWorld {
	world := &strictWorld{
		fakeWorld: newFakeWorld(t),
		deployed:  map[string]string{},
		givenURLs: map[string]string{},
	}
	for _, version := range []string{"1.0.0", "2.0.0"} {
		world.bundles.pushBundle(t, "a", version, decodeBundleDocument(t, strictBundleJSON))
		pushForeignBundle(t, world.fakeWorld, "b", version, decodeBundleDocument(t, fmt.Sprintf(strictDependentBundleJSON, "a")))
		pushForeignBundle(t, world.fakeWorld, "c", version, decodeBundleDocument(t, fmt.Sprintf(strictDependentBundleJSON, "b")))
		world.bundles.pushBundle(t, "d", version, decodeBundleDocument(t, fmt.Sprintf(strictDependentBundleJSON, "a")))

		world.handleInstaller("a", version, "")
		world.handleInstaller("b", version, "a")
		world.handleInstaller("c", version, "b")
		world.handleInstaller("d", version, "a")
	}
	return world
}

func (w *strictWorld) handleInstaller(name, version, dependencyName string) {
	installerImage := "registry.example.com/shop/" + name + ":" + version + "-installer"
	w.driver.RegisterProgram(installerImage, func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
		return w.runInstaller(name, version, dependencyName, operation)
	})
}

func (w *strictWorld) runInstaller(name, version, dependencyName string, operation driver.Operation) driver.Exit {
	w.mu.Lock()
	defer w.mu.Unlock()
	action := operation.Action + " " + name + " " + version
	deployedVersion, isDeployed := w.deployed[name]

	// Find what nemo should not have run
	isFullyDeployed := isDeployed && deployedVersion != partialDeployment
	if operation.Action == "install" && isFullyDeployed {
		w.wrongActions = append(w.wrongActions, action+" over "+deployedVersion)
	}
	if operation.Action != "install" && !isDeployed {
		w.wrongActions = append(w.wrongActions, action+" of what is not deployed")
	}
	if operation.Action != "uninstall" && dependencyName != "" {
		dependencyURL := operation.Environment["UP"]
		if dependencyURL != w.givenURLs[dependencyName] {
			w.wrongActions = append(w.wrongActions, action+" with the output "+dependencyURL)
		}
	}

	if w.failingInstallation == name {
		w.installerActions = append(w.installerActions, action+", which fails")
		if !isDeployed {
			w.deployed[name] = partialDeployment
		}
		return driver.Exit{Code: 1, Message: "no"}
	}
	w.installerActions = append(w.installerActions, action)
	if operation.Action == "uninstall" {
		delete(w.deployed, name)
		return driver.Exit{}
	}
	w.deployed[name] = version + " " + operation.Environment["SIZE"]
	w.givenURLs[name] = name + " " + version
	return driver.Exit{
		Outputs: map[string][]byte{"url": []byte(w.givenURLs[name])},
	}
}
