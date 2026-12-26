package kubernetes

import (
	"context"
	"fmt"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/labels"
)

// maxSecretContentSize is the number of bytes of inputs in one Secret. Kubernetes
// refuses a Secret over 1 MiB. The rest is for the names of the inputs and for the
// index.
const maxSecretContentSize = 768 << 10

// inputSecretList spreads the inputs of a run over as many Secrets as needed.
type inputSecretList struct {
	jobName string
	runID   string
	secrets []*corev1.Secret
	// lastSecretSize is the number of bytes of inputs in the last Secret.
	lastSecretSize int
}

// addInput puts an input in the last Secret, or in a new one if it does not fit.
// It returns the place of the input.
func (l *inputSecretList) addInput(key string, value []byte) contract.InputChunk {
	if len(l.secrets) == 0 || l.lastSecretSize+len(value) > maxSecretContentSize {
		l.secrets = append(l.secrets, &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name: formatSecretName(l.jobName, l.runID, len(l.secrets)),
			},
			Immutable: new(true),
			Data:      map[string][]byte{},
		})
		l.lastSecretSize = 0
	}
	lastSecret := l.secrets[len(l.secrets)-1]
	lastSecret.Data[key] = value
	l.lastSecretSize += len(value)
	return contract.InputChunk{
		Secret: lastSecret.Name,
		Key:    key,
	}
}

// formatSecretName returns the name of a Secret of a run. It has a hash of the
// run ID, because the Job of the next run may have the same name while the
// cluster still deletes the Secrets of this one.
func formatSecretName(jobName string, runID string, secretIndex int) string {
	return fmt.Sprintf("%s-%s-in-%d", jobName, labels.HashValue(runID)[:8], secretIndex)
}

// findMissingSecret returns the name of the last Secret of a Job if it does not
// exist. Start creates the Secrets in the order of the volumes, and the pod of the
// Job cannot start without the last one. If the account of nemo may not read the
// Secrets, nobody knows, and the name is empty.
func (d *Driver) findMissingSecret(ctx context.Context, kubernetesClient kubernetes.Interface, job batchv1.Job) (string, error) {
	lastSecretName := ""
	for _, volume := range job.Spec.Template.Spec.Volumes {
		if volume.Secret != nil {
			lastSecretName = volume.Secret.SecretName
		}
	}
	_, err := kubernetesClient.CoreV1().Secrets(d.settings.Namespace).Get(ctx, lastSecretName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return lastSecretName, nil
		}
		if apierrors.IsForbidden(err) {
			return "", nil
		}
		return "", err
	}
	return "", nil
}
