// Package kubesim is a cluster in memory, for the tests of the kubernetes
// driver. It is the fake clientset of client-go, which only stores the objects, and
// what a cluster does with a Job:
//
//   - It creates the pod of the Job and runs it. The installer is a Go function, a
//     Program. gill does not run: kubesim does itself what gill prepare and gill
//     entrypoint do, with the Secrets and with the outputs.
//   - It stops the Job when its deadline becomes 1 second, the value that Stop
//     writes. It ignores any other deadline.
//   - It deletes the pod and the Secrets of a Job that is deleted.
//
// kubesim writes the pods and the Jobs with the same clientset as the driver. So a
// test that refuses a request on them, with PrependReactor, refuses it to kubesim
// too. It always reads the Secrets.
package kubesim

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// maxSecretSize is the size over which Kubernetes refuses a Secret.
const maxSecretSize = 1 << 20

// Cluster is the fake clientset and the pods that run.
type Cluster struct {
	Client *fake.Clientset

	mu sync.Mutex
	// gracePeriod is the time that an installer has between SIGTERM and SIGKILL.
	gracePeriod time.Duration
	// programs has the program of each invocation image, by the name of the image.
	programs map[string]Program
	// podRuns has the pod of each Job, by namespace/job.
	podRuns map[string]*podRun
	// containerLogs has the log of each container, by namespace/pod/container.
	containerLogs map[string]*containerLog
	preparedPods  []PreparedPod
}

// New returns a cluster that runs until the test ends.
func New(t testing.TB) *Cluster {
	cluster := &Cluster{
		Client:        fake.NewClientset(),
		gracePeriod:   2 * time.Second,
		programs:      map[string]Program{},
		podRuns:       map[string]*podRun{},
		containerLogs: map[string]*containerLog{},
	}

	cluster.Client.PrependReactor("create", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		object := action.(k8stesting.CreateAction).GetObject()
		accessor, err := meta.Accessor(object)
		if err == nil && accessor.GetUID() == "" {
			accessor.SetUID(types.UID(newRandomID()))
			accessor.SetCreationTimestamp(metav1.Now())
		}
		secret, isSecret := object.(*corev1.Secret)
		if isSecret {
			secretSize := 0
			for _, value := range secret.Data {
				secretSize += len(value)
			}
			if secretSize > maxSecretSize {
				return true, nil, apierrors.NewInvalid(schema.GroupKind{Kind: "Secret"}, secret.Name, nil)
			}
		}
		return false, nil, nil
	})

	cluster.Client.PrependReactor("delete", "jobs", func(action k8stesting.Action) (bool, runtime.Object, error) {
		deletion := action.(k8stesting.DeleteActionImpl)
		propagationPolicy := deletion.DeleteOptions.PropagationPolicy
		if propagationPolicy == nil || *propagationPolicy != metav1.DeletePropagationForeground {
			return false, nil, nil
		}
		return cluster.deleteJobInForeground(deletion), nil, nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	jobWatcher, err := cluster.Client.BatchV1().Jobs("").Watch(ctx, metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	go cluster.watchJobs(ctx, jobWatcher)
	return cluster
}

// SetGracePeriod sets the time that an installer has between SIGTERM and SIGKILL.
// The grace period of the pods is ignored.
func (c *Cluster) SetGracePeriod(gracePeriod time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gracePeriod = gracePeriod
}

// RegisterProgram sets what an invocation image does, at any digest.
func (c *Cluster) RegisterProgram(image string, program Program) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.programs[image] = program
}

func newRandomID() string {
	randomBytes := make([]byte, 8)
	_, _ = rand.Read(randomBytes)
	return hex.EncodeToString(randomBytes)
}
