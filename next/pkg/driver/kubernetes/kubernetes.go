// Package kubernetes runs an installer as a Job of a cluster. The target may be
// outside the cluster: the installer then reaches its Docker over tcp:// with
// TLS.
//
// The driver creates the Job first, with a deadline and a TTL. Then it creates
// the Secrets with the inputs. The Job owns them, and its pod waits for them.
//
// gill is the program of nemo that runs beside an installer, in its pod. The init
// container runs gill prepare, which writes the inputs as files. The main container
// runs gill entrypoint, which starts the installer, forwards the signals to it, and
// prints its outputs in the log. The outputs are sealed, because more people can
// usually read a log than a Secret. The installer knows nothing of gill, so the
// driver also runs the bundles of other tools, such as those of Porter.
//
// The account of nemo must be able to create, get, list, patch and delete Jobs,
// to get and list pods, to read their logs, and to create and get Secrets. Give
// nemo a namespace of its own, because this account can read every Secret of
// the namespace.
package kubernetes

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plugin"
)

// Name is the driver's name in a manifest.
const Name = "kubernetes"

var _ driver.Driver = (*Driver)(nil)

// Driver runs installers as Jobs.
type Driver struct {
	config       plugin.Config
	settings     Settings
	events       event.Sink
	podLogOpener PodLogOpener
	pollInterval time.Duration

	mu               sync.Mutex
	kubernetesClient kubernetes.Interface
	// runKeys has the keys of the runs that this driver started. A key seals the
	// outputs of its run. It is stored by the name of its Secret.
	runKeys sync.Map
}

// Option changes how New builds the driver.
type Option func(*Driver)

// PodLogOpener opens the log of a container.
type PodLogOpener func(ctx context.Context, namespace string, podName string, options *corev1.PodLogOptions) (io.ReadCloser, error)

// WithClient sets the client of the cluster. By default, the driver connects to
// the cluster of its settings at the first call that needs it.
func WithClient(kubernetesClient kubernetes.Interface) Option {
	return func(d *Driver) { d.kubernetesClient = kubernetesClient }
}

// WithPodLogOpener sets the function that opens the log of a container. By
// default, the client of the cluster opens it.
func WithPodLogOpener(podLogOpener PodLogOpener) Option {
	return func(d *Driver) { d.podLogOpener = podLogOpener }
}

// WithPollInterval sets the time between two reads of a Job. The default is one
// second.
func WithPollInterval(interval time.Duration) Option {
	return func(d *Driver) { d.pollInterval = interval }
}

// Open returns the driver of a manifest. It connects to the cluster at the
// first call that needs it.
func Open(config plugin.Config) (driver.Driver, error) {
	return New(config)
}

// New returns the driver of a manifest, changed by the options.
func New(config plugin.Config, options ...Option) (*Driver, error) {
	d := &Driver{
		config:       config,
		settings:     Settings{GracePeriod: Duration(DefaultGracePeriod)},
		events:       config.Events,
		pollInterval: time.Second,
	}
	d.podLogOpener = d.openPodLog
	if err := config.Settings.Decode(&d.settings); err != nil {
		return nil, err
	}
	for _, option := range options {
		option(d)
	}
	return d, nil
}

// Capabilities reports that the installers do not run on the Docker of the
// target.
func (d *Driver) Capabilities() driver.Capabilities {
	return driver.Capabilities{RunsOutsideTarget: true}
}

// Close does nothing: no connection stays open.
func (d *Driver) Close() error {
	return nil
}

// connect returns the client of the cluster. It creates the client at the first
// call.
func (d *Driver) connect() (kubernetes.Interface, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.kubernetesClient != nil {
		return d.kubernetesClient, nil
	}
	kubernetesClient, err := d.settings.NewClient(d.config)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to the Kubernetes cluster that runs the installers: %w", err)
	}
	d.kubernetesClient = kubernetesClient
	return d.kubernetesClient, nil
}

func (d *Driver) openPodLog(ctx context.Context, namespace string, podName string, options *corev1.PodLogOptions) (io.ReadCloser, error) {
	kubernetesClient, err := d.connect()
	if err != nil {
		return nil, err
	}
	return kubernetesClient.CoreV1().Pods(namespace).GetLogs(podName, options).Stream(ctx)
}
