package orchestratortest

import (
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/target"
)

// Harness gives the suite an empty target, and functions that change the target as a
// user or an installer would.
type Harness struct {
	// Open opens the orchestrator of a stack.
	Open func(stackName string) orchestrator.Orchestrator
	// OpenOnOneMachine opens the orchestrator of a stack on a target of one machine, the only
	// kind that images are loaded on. It is nil if the target of Open is one.
	OpenOnOneMachine func(stackName string) orchestrator.Orchestrator
	// AddInstallationNetwork creates a network, as the installer of an installation
	// does. If the stack is empty, it creates it as the user does by hand.
	AddInstallationNetwork func(stackName, installation string, network target.Network)
	// AddInstallationVolume creates a volume, as the installer of an installation
	// does. If the stack is empty, it creates it as the user does by hand.
	AddInstallationVolume func(stackName, installation string, volume target.Volume)
	// StartServiceOnNetwork starts a service on a network, as gill does. If the stack
	// is empty, it starts it as the user does by hand.
	StartServiceOnNetwork func(networkName string, service target.Attachment)
	// StartService starts a service that prints lines. The service keeps
	// running, or succeeds if it is a job. StartService returns when the target
	// shows it. It is nil if the suite must not test the services of the
	// orchestrator.
	StartService func(service target.Attachment, lines string, isJob bool)
	// UpdatesNetworksInPlace is true if the target can change a network while
	// services use it.
	UpdatesNetworksInPlace bool
	// VolumeOptions has the options that the orchestrator needs to create a
	// volume.
	VolumeOptions map[string]string
}

// TestOrchestrator checks that an orchestrator does what the interfaces of the
// package orchestrator say. Each test has a new Harness. If the orchestrator
// has none of the optional interfaces, the Harness only needs Open.
func TestOrchestrator(t *testing.T, newHarness func(t *testing.T) Harness) {
	t.Run("GetIdentity", func(t *testing.T) {
		openedOrchestrator := newHarness(t).Open("shop")
		identity, err := openedOrchestrator.GetIdentity(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if identity.IsZero() {
			t.Fatal("expected an identity")
		}
		secondIdentity, err := openedOrchestrator.GetIdentity(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if secondIdentity != identity {
			t.Errorf("expected the same identity at each call, got %v and %v", identity, secondIdentity)
		}
	})
	t.Run("GetAccess", func(t *testing.T) {
		access, err := newHarness(t).Open("shop").GetAccess(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(access.Environment) == 0 && len(access.Files) == 0 && access.Socket == "" {
			t.Error("expected an environment, files or a socket to reach the target")
		}
	})

	openedOrchestrator := newHarness(t).Open("shop")
	if _, ok := openedOrchestrator.(orchestrator.NetworkManager); ok {
		t.Run("networks", func(t *testing.T) { testNetworks(t, newHarness) })
	}
	if _, ok := openedOrchestrator.(orchestrator.VolumeManager); ok {
		t.Run("volumes", func(t *testing.T) { testVolumes(t, newHarness) })
	}
	if _, ok := openedOrchestrator.(orchestrator.ImageLoader); ok {
		t.Run("images", func(t *testing.T) { testImages(t, newHarness) })
	}
	if _, ok := openedOrchestrator.(orchestrator.ServiceReader); ok {
		t.Run("services of a stack that is not installed", func(t *testing.T) {
			serviceReader := newHarness(t).Open("shop").(orchestrator.ServiceReader)
			services, err := serviceReader.ListServices(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(services) > 0 {
				t.Errorf("expected no service, got %v", services)
			}
			_, err = serviceReader.GetServiceLogs(t.Context(), "api", orchestrator.LogOptions{})
			if !errdefs.IsNotFound(err) {
				t.Errorf("expected ErrNotFound for the logs of a missing service, got %v", err)
			}
		})
	}
	if newHarness(t).StartService != nil {
		t.Run("services", func(t *testing.T) { testServices(t, newHarness) })
	}
}
