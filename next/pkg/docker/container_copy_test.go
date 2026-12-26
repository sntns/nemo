package docker_test

import (
	"context"
	"strings"
	"testing"

	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
)

type copyRecorder struct {
	client.APIClient
	options client.CopyToContainerOptions
}

func (r *copyRecorder) CopyToContainer(_ context.Context, _ string, options client.CopyToContainerOptions) (client.CopyToContainerResult, error) {
	r.options = options
	return client.CopyToContainerResult{}, nil
}

// With CopyUIDGID, Docker gives every file to the user of the image, whatever the
// archive says: the uid of a config would be lost.
func TestContainerCopyKeepsTheOwnersOfTheArchive(t *testing.T) {
	recorder := &copyRecorder{}
	err := docker.New(recorder).ContainerCopy(t.Context(), strings.Repeat("a", 64), "/", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if recorder.options.CopyUIDGID {
		t.Error("expected a copy without CopyUIDGID, got one with it")
	}
}
