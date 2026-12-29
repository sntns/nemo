package engine

import (
	"context"
	"sync"

	"github.com/sntns/nemo/internal/dockerhost"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

// connectTarget connects the target. If the manifest names no orchestrator, the error says
// that subject, an installation or the stack, needs one.
func (s *stackSession) connectTarget(ctx context.Context, subject string) (targetConnection, error) {
	if s.orchestrator == nil {
		return targetConnection{}, errdefs.NewInvalidFieldError("target.orchestrator", "required to deploy %s", subject)
	}

	connectStep := event.Event{
		Action:   event.ActionConnect,
		Resource: "target:" + s.manifest.Target.Orchestrator,
	}
	if s.orchestrator.Capabilities().HasDocker {
		connectStep.Text = dockerhost.DescribeEndpoint(target.Endpoint{
			Host:    s.manifest.Target.Host,
			Context: s.manifest.Target.Context,
			Socket:  s.manifest.Target.Socket,
		})
	}
	var targetID records.TargetID
	err := event.RunStep(s.events, connectStep, func() error {
		identity, err := s.orchestrator.GetIdentity(ctx)
		targetID = identity
		return err
	})
	if err != nil {
		return targetConnection{}, err
	}

	address, err := s.readTargetAddress()
	if err != nil {
		return targetConnection{}, err
	}
	networkManager, _ := s.orchestrator.(orchestrator.NetworkManager)
	volumeManager, _ := s.orchestrator.(orchestrator.VolumeManager)
	serviceReader, _ := s.orchestrator.(orchestrator.ServiceReader)
	imageRemover, _ := s.orchestrator.(orchestrator.ImageRemover)
	imageLoader, _ := s.orchestrator.(orchestrator.ImageLoader)
	return targetConnection{
		orchestrator: s.orchestrator,
		targetID:     targetID,
		address:      address,
		getAccess: sync.OnceValues(func() (target.Access, error) {
			return s.orchestrator.GetAccess(ctx)
		}),
		networkManager: networkManager,
		volumeManager:  volumeManager,
		serviceReader:  serviceReader,
		imageRemover:   imageRemover,
		imageLoader:    imageLoader,
	}, nil
}
