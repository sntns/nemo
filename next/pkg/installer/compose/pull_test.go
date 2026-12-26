package compose

import (
	"context"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/event"
)

// fakeImageStore is a Docker whose registry has another image than its own under
// the same name.
type fakeImageStore struct {
	client.APIClient
	pulled bool
}

func (f *fakeImageStore) ImageInspect(context.Context, string, ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	var result client.ImageInspectResult
	result.ID = "sha256:old"
	if f.pulled {
		result.ID = "sha256:new"
	}
	return result, nil
}

func (f *fakeImageStore) ImagePull(context.Context, string, client.ImagePullOptions) (client.ImagePullResponse, error) {
	f.pulled = true
	return fakePullResponse{}, nil
}

type fakePullResponse struct {
	client.ImagePullResponse
}

func (fakePullResponse) Wait(context.Context) error { return nil }

// Two services that share an image both have the old one: the second one finds
// the image pulled already.
func TestPullImagesOfTwoServices(t *testing.T) {
	project := newWebProject(func(web *types.ServiceConfig, _ *types.Project) {
		web.PullPolicy = types.PullPolicyAlways
	})
	worker := project.Compose.Services["web"]
	worker.Name = "worker"
	project.Compose.Services["worker"] = worker
	deployer := newDeployer(&fakeImageStore{}, event.SinkOrDiscard(nil))

	updatedImages, err := deployer.pullImages(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	for _, serviceName := range []string{"web", "worker"} {
		if !updatedImages[project.Compose.Services[serviceName].Image] {
			t.Errorf("expected a new container for %s", serviceName)
		}
	}
}
