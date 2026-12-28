//go:build integration

package main_test

import (
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/moby/moby/api/pkg/authconfig"
	registrytypes "github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/internal/testutil/registry"
	"github.com/sntns/nemo/next/pkg/records"
)

// singleLogin is a keychain that has one login, for every registry.
type singleLogin struct {
	user     string
	password string
}

func (login singleLogin) Resolve(authn.Resource) (authn.Authenticator, error) {
	return &authn.Basic{
		Username: login.user,
		Password: login.password,
	}, nil
}

// The images of a bundle are pulled from where they were copied, with the login of the
// person who runs nemo.
func TestInstallFromPrivateRegistry(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		registryPort := testDaemon.Ports[0]
		if stack.orchestratorName == "swarm" {
			registryPort = testDaemon.Ports[1]
		}
		privateRegistry, err := registry.Start(t.Context(), stack.dockerClient, registry.Options{
			Port:      registryPort,
			IsPrivate: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := privateRegistry.Stop(); err != nil {
				t.Error(err)
			}
		})
		privateImage := stack.pushBusyboxImage(privateRegistry.Host)
		stack.createDefaultNetwork()
		web := stack.newInstallation("web", strings.Replace(sleepYAML, "    volumes:", "    pull_policy: always\n    volumes:", 1))
		web.parameters["SECONDS"] = "3600"
		web.parameters["nemo-timeout"] = "20s"
		web.imageAddresses = map[string]string{"docker.io/library/busybox:1.37": privateImage}

		web.keychain = singleLogin{user: registry.User, password: "wrong"}
		result := web.run("install")
		if result.Status != records.Failed {
			t.Errorf("expected an install with a wrong login to fail, got %+v", result)
		}
		if !strings.Contains(result.Reason, privateImage) && !strings.Contains(result.Reason, "authorization failed") {
			t.Errorf("expected the reason to be the image or the login, got %q", result.Reason)
		}

		web.keychain = singleLogin{user: registry.User, password: registry.Password}
		web.mustRun("install")
		installedContainer := stack.getRunningContainer("web")
		if installedContainer.Config.Image != privateImage {
			t.Errorf("expected the service to run %s, got %s", privateImage, installedContainer.Config.Image)
		}

		if web.mustRun("upgrade") {
			t.Error("expected an upgrade with the same login to say that it changed nothing")
		}
		if containerID := stack.getRunningContainer("web").ID; containerID != installedContainer.ID {
			t.Errorf("expected the container %s to go on, got %s", installedContainer.ID, containerID)
		}
		if strings.Contains(stack.formatEvents(), registry.Password) {
			t.Error("expected the password not to be in the events")
		}

		web.mustRun("uninstall")
		if _, err := stack.dockerClient.ImageRemove(t.Context(), privateImage, client.ImageRemoveOptions{Force: true}); err != nil {
			t.Error(err)
		}
	})
}

// pushBusyboxImage copies busybox to a private registry, and returns its address there. Only
// the image of this platform is pushed: its digest is not that of busybox.
func (stack *testStack) pushBusyboxImage(registryHost string) string {
	stack.t.Helper()
	pushedTag := registryHost + "/busybox:1.37"
	_, err := stack.dockerClient.ImageTag(stack.t.Context(), client.ImageTagOptions{
		Source: busyboxImage,
		Target: pushedTag,
	})
	if err != nil {
		stack.t.Fatal(err)
	}
	encodedLogin, err := authconfig.Encode(registrytypes.AuthConfig{
		Username: registry.User,
		Password: registry.Password,
	})
	if err != nil {
		stack.t.Fatal(err)
	}

	pushProgress, err := stack.dockerClient.ImagePush(stack.t.Context(), pushedTag, client.ImagePushOptions{RegistryAuth: encodedLogin})
	if err != nil {
		stack.t.Fatal(err)
	}
	pushOutput, err := io.ReadAll(pushProgress)
	if err != nil {
		stack.t.Fatal(err)
	}
	foundDigests := regexp.MustCompile(`digest: (sha256:[0-9a-f]{64})`).FindAllStringSubmatch(string(pushOutput), -1)
	if len(foundDigests) == 0 {
		stack.t.Fatalf("%s was not pushed: %s", pushedTag, pushOutput)
	}
	pushedDigest := foundDigests[len(foundDigests)-1][1]

	if _, err := stack.dockerClient.ImageRemove(stack.t.Context(), pushedTag, client.ImageRemoveOptions{}); err != nil {
		stack.t.Fatal(err)
	}
	return registryHost + "/busybox@" + pushedDigest
}
