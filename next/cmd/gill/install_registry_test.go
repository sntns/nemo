//go:build integration

package main_test

import (
	"archive/tar"
	"bytes"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/records"
)

const (
	registryUser     = "bot"
	registryPassword = "s3cret"
	// registryPasswordFile is what htpasswd -nbB gives for that user.
	registryPasswordFile = "bot:$2y$05$tW9FbYFBje2eHmDOnMgPLe/FW2ekh6MySdMSHvt3h7HWPdrbEKtqO\n"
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
		registryPort := "5073"
		if stack.orchestratorName == "swarm" {
			registryPort = "5074"
		}
		stack.startPrivateRegistry(registryPort)
		privateImage := stack.pushBusyboxImage(registryPort)
		stack.createDefaultNetwork()
		web := stack.newInstallation("web", strings.Replace(sleepYAML, "    volumes:", "    pull_policy: always\n    volumes:", 1))
		web.parameters["SECONDS"] = "3600"
		web.parameters["nemo-timeout"] = "20s"
		web.imageAddresses = map[string]string{"docker.io/library/busybox:1.37": privateImage}

		web.keychain = singleLogin{user: registryUser, password: "wrong"}
		result := web.run("install")
		if result.Status != records.Failed {
			t.Errorf("expected an install with a wrong login to fail, got %+v", result)
		}
		if !strings.Contains(result.Reason, privateImage) && !strings.Contains(result.Reason, "authorization failed") {
			t.Errorf("expected the reason to be the image or the login, got %q", result.Reason)
		}

		web.keychain = singleLogin{user: registryUser, password: registryPassword}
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
		if strings.Contains(stack.formatEvents(), registryPassword) {
			t.Error("expected the password not to be in the events")
		}

		web.mustRun("uninstall")
		if _, err := stack.dockerClient.ImageRemove(t.Context(), privateImage, client.ImageRemoveOptions{Force: true}); err != nil {
			t.Error(err)
		}
	})
}

// startPrivateRegistry starts a registry in the Docker, which asks for the login of
// registryUser.
func (stack *testStack) startPrivateRegistry(port string) {
	stack.t.Helper()
	createdContainer, err := stack.dockerClient.ContainerCreate(stack.t.Context(), client.ContainerCreateOptions{
		Config: &container.Config{
			Image:  "registry:3",
			Labels: map[string]string{labels.Stack: stack.name},
			Env: []string{
				"REGISTRY_AUTH=htpasswd",
				"REGISTRY_AUTH_HTPASSWD_REALM=test",
				"REGISTRY_AUTH_HTPASSWD_PATH=/passwords",
				"OTEL_TRACES_EXPORTER=none",
			},
		},
		HostConfig: &container.HostConfig{
			PortBindings: network.PortMap{
				network.MustParsePort("5000/tcp"): {{HostPort: port}},
			},
		},
	})
	if err != nil {
		stack.t.Fatal(err)
	}

	var archiveContent bytes.Buffer
	archive := tar.NewWriter(&archiveContent)
	header := &tar.Header{
		Name: "passwords",
		Mode: 0o644,
		Size: int64(len(registryPasswordFile)),
	}
	if err := archive.WriteHeader(header); err != nil {
		stack.t.Fatal(err)
	}
	if _, err := io.WriteString(archive, registryPasswordFile); err != nil {
		stack.t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		stack.t.Fatal(err)
	}
	_, err = stack.dockerClient.CopyToContainer(stack.t.Context(), createdContainer.ID, client.CopyToContainerOptions{
		DestinationPath: "/",
		Content:         &archiveContent,
	})
	if err != nil {
		stack.t.Fatal(err)
	}
	_, err = stack.dockerClient.ContainerStart(stack.t.Context(), createdContainer.ID, client.ContainerStartOptions{})
	if err != nil {
		stack.t.Fatal(err)
	}
}

// pushBusyboxImage copies busybox to the registry, once it answers, and returns its address
// there. Only the image of this platform is pushed: its digest is not that of busybox.
func (stack *testStack) pushBusyboxImage(registryPort string) string {
	stack.t.Helper()
	pushedTag := "localhost:" + registryPort + "/busybox:1.37"
	_, err := stack.dockerClient.ImageTag(stack.t.Context(), client.ImageTagOptions{
		Source: busyboxImage,
		Target: pushedTag,
	})
	if err != nil {
		stack.t.Fatal(err)
	}
	encodedLogin, err := authconfig.Encode(registry.AuthConfig{
		Username: registryUser,
		Password: registryPassword,
	})
	if err != nil {
		stack.t.Fatal(err)
	}

	pushedDigest := ""
	digestPattern := regexp.MustCompile(`digest: (sha256:[0-9a-f]{64})`)
	for range 20 {
		time.Sleep(500 * time.Millisecond)
		pushProgress, err := stack.dockerClient.ImagePush(stack.t.Context(), pushedTag, client.ImagePushOptions{RegistryAuth: encodedLogin})
		if err != nil {
			continue
		}
		pushOutput, err := io.ReadAll(pushProgress)
		foundDigests := digestPattern.FindAllStringSubmatch(string(pushOutput), -1)
		if err == nil && len(foundDigests) > 0 {
			pushedDigest = foundDigests[len(foundDigests)-1][1]
			break
		}
		stack.t.Logf("pushing %s: %s, %v", pushedTag, pushOutput, err)
	}
	if pushedDigest == "" {
		stack.t.Fatalf("%s was not pushed", pushedTag)
	}

	if _, err := stack.dockerClient.ImageRemove(stack.t.Context(), pushedTag, client.ImageRemoveOptions{}); err != nil {
		stack.t.Fatal(err)
	}
	// A run that was cut may have left the image: it is to be pulled.
	privateImage := "localhost:" + registryPort + "/busybox@" + pushedDigest
	_, _ = stack.dockerClient.ImageRemove(stack.t.Context(), privateImage, client.ImageRemoveOptions{})
	return privateImage
}
