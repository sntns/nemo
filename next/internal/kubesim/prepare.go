package kubesim

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/sntns/nemo/next/pkg/contract"
)

// PreparedPod is what the init container of a pod received.
type PreparedPod struct {
	Pod string
	// GillImage is the image of the init container, which has gill.
	GillImage string
	// Secrets has the number of bytes of each Secret, by its name.
	Secrets map[string]int
	Files   map[string][]byte
}

// ListPreparedPods returns the pods whose init container has succeeded, in order.
func (c *Cluster) ListPreparedPods() []PreparedPod {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.preparedPods)
}

// preparedInputs is what gill prepare gives the installer.
type preparedInputs struct {
	secretSizes map[string]int
	files       map[string][]byte
	// runKey is the key that the outputs are sealed with.
	runKey []byte
}

// prepareInputs does what gill prepare does with the Secrets of a pod. As a node
// does, it waits for a Secret that does not exist, until the pod is stopped.
func (c *Cluster) prepareInputs(ctx context.Context, pod *corev1.Pod, stopRequested <-chan struct{}) (preparedInputs, error) {
	// Wait for the Secrets
	secretContents := map[string]map[string][]byte{}
	secretSizes := map[string]int{}
	for _, volume := range pod.Spec.Volumes {
		if volume.Secret == nil {
			continue
		}
		var secret *corev1.Secret
		for {
			foundSecret, err := c.getSecret(pod.Namespace, volume.Secret.SecretName)
			if err == nil {
				secret = foundSecret
				break
			}
			if !apierrors.IsNotFound(err) || isClosed(stopRequested) || ctx.Err() != nil {
				return preparedInputs{}, fmt.Errorf("prepare: %w", err)
			}
			time.Sleep(10 * time.Millisecond)
		}
		if secret.Immutable == nil || !*secret.Immutable {
			return preparedInputs{}, fmt.Errorf("prepare: secret %s is mutable", secret.Name)
		}
		secretContents[secret.Name] = maps.Clone(secret.Data)
		for _, value := range secret.Data {
			secretSizes[secret.Name] += len(value)
		}
	}

	// Read the index and the key, which are in the same Secret
	var inputsIndex contract.InputsIndex
	var runKey []byte
	for _, secretContent := range secretContents {
		indexJSON, ok := secretContent[contract.IndexEntry]
		if !ok {
			continue
		}
		if err := json.Unmarshal(indexJSON, &inputsIndex); err != nil {
			return preparedInputs{}, fmt.Errorf("prepare: index: %w", err)
		}
		runKey = secretContent[contract.RunKeyEntry]
	}

	// Put the files together
	files := map[string][]byte{}
	for path, inputFile := range inputsIndex.Files {
		var content bytes.Buffer
		for _, chunk := range inputFile.Chunks {
			chunkContent, ok := secretContents[chunk.Secret][chunk.Key]
			if !ok {
				return preparedInputs{}, fmt.Errorf("prepare: %s: chunk %s/%s missing", path, chunk.Secret, chunk.Key)
			}
			content.Write(chunkContent)
		}
		files[path] = content.Bytes()
	}
	return preparedInputs{
		secretSizes: secretSizes,
		files:       files,
		runKey:      runKey,
	}, nil
}

// getSecret reads a Secret as a node does: a test that refuses the Secrets to nemo
// does not refuse them to the node.
func (c *Cluster) getSecret(namespace, name string) (*corev1.Secret, error) {
	object, err := c.Client.Tracker().Get(corev1.SchemeGroupVersion.WithResource("secrets"), namespace, name)
	if err != nil {
		return nil, err
	}
	return object.(*corev1.Secret), nil
}
