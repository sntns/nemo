// Package cluster runs a Kubernetes cluster of one node in a container, for the integration
// tests. The container is privileged, so run it on the Docker that the tests start.
package cluster

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

// Image is the image of the cluster. The Docker that runs it has to have it.
const Image = "rancher/k3s:v1.34.2-k3s1"

// startTimeout counts the pull of the image that every pod needs.
const startTimeout = 2 * time.Minute

// Cluster is a cluster that runs. Its containers have the network of its Docker, so it pulls
// from a registry of this Docker by the name that this machine uses.
type Cluster struct {
	// Kubeconfig is a kubeconfig of its administrator, for this machine.
	Kubeconfig []byte

	dockerClient client.APIClient
	containerID  string
}

// Start starts a cluster, and waits until a pod can run in the namespace default. port is one
// of the Ports of a daemon, so that this machine reaches the cluster.
func Start(ctx context.Context, dockerClient client.APIClient, port string) (*Cluster, error) {
	cluster := &Cluster{dockerClient: dockerClient}
	if err := cluster.start(ctx, port); err != nil {
		return nil, errors.Join(fmt.Errorf("starting a Kubernetes cluster for the tests: %w", err), cluster.Stop())
	}
	return cluster, nil
}

func (cluster *Cluster) start(ctx context.Context, port string) error {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	createdContainer, err := cluster.dockerClient.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config: &container.Config{
			Image: Image,
			Cmd: []string{
				"server",
				"--https-listen-port=" + port,
				"--disable=coredns,local-storage,metrics-server,servicelb,traefik",
			},
		},
		HostConfig: &container.HostConfig{
			Privileged:  true,
			NetworkMode: "host",
		},
	})
	if err != nil {
		return err
	}
	cluster.containerID = createdContainer.ID
	if _, err := cluster.dockerClient.ContainerStart(ctx, cluster.containerID, client.ContainerStartOptions{}); err != nil {
		return err
	}

	for {
		err := cluster.checkReady(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("it is not ready: %w", err)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// checkReady returns an error if a pod cannot run yet: the node is not ready, or the
// namespace has no account for its pods.
func (cluster *Cluster) checkReady(ctx context.Context) error {
	kubeconfig, err := cluster.readKubeconfig(ctx)
	if err != nil {
		return err
	}
	config, err := clientcmd.RESTConfigFromKubeConfig(kubeconfig)
	if err != nil {
		return err
	}
	kubernetesClient, err := kubernetes.NewForConfig(config)
	if err != nil {
		return err
	}
	if _, err := kubernetesClient.CoreV1().ServiceAccounts(metav1.NamespaceDefault).Get(ctx, "default", metav1.GetOptions{}); err != nil {
		return err
	}
	nodes, err := kubernetesClient.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return err
	}
	for _, node := range nodes.Items {
		for _, condition := range node.Status.Conditions {
			if condition.Type == corev1.NodeReady && condition.Status == corev1.ConditionTrue {
				cluster.Kubeconfig = kubeconfig
				return nil
			}
		}
	}
	return errors.New("its node is not ready")
}

func (cluster *Cluster) readKubeconfig(ctx context.Context) ([]byte, error) {
	copiedFile, err := cluster.dockerClient.CopyFromContainer(ctx, cluster.containerID, client.CopyFromContainerOptions{
		SourcePath: "/etc/rancher/k3s/k3s.yaml",
	})
	if err != nil {
		return nil, err
	}
	defer copiedFile.Content.Close()
	archive := tar.NewReader(copiedFile.Content)
	if _, err := archive.Next(); err != nil {
		return nil, err
	}
	return io.ReadAll(archive)
}

// Stop removes the cluster, with what runs in it.
func (cluster *Cluster) Stop() error {
	if cluster.containerID == "" {
		return nil
	}
	_, err := cluster.dockerClient.ContainerRemove(context.Background(), cluster.containerID, client.ContainerRemoveOptions{
		Force:         true,
		RemoveVolumes: true,
	})
	return err
}
