package docker_test

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

const imageDigest = "@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// fakeInstaller is what an image does. It returns its exit code. terminated is
// closed when the container gets a SIGTERM.
type fakeInstaller func(runningContainer *fakeContainer, terminated <-chan struct{}) int

// fakeDocker is a Docker whose images are Go functions.
type fakeDocker struct {
	client.APIClient
	// images are the images that it has.
	images map[string]fakeInstaller
	// imageUser is the user of its images.
	imageUser string
	// passwd is the file /etc/passwd of its images. It is empty if they have none.
	passwd string
	// logDriver is its default log driver.
	logDriver string
	// beforeCalls are called at the requests that they name: ImageInspect,
	// ContainerCreate, CopyToContainer, ContainerStart, CopyFromContainer.
	// afterStart is called once a container is starting.
	beforeCalls map[string]func()
	afterStart  func()
	// callErrors are the answers to the requests that they name.
	callErrors map[string]error
	// outputType is the type of the file that an installer writes as an output.
	outputType byte

	mu         sync.Mutex
	changed    *sync.Cond
	containers map[string]*fakeContainer
	// registryLogins are the logins given with each pull.
	registryLogins []string
	// listFilters are those of the last list of containers.
	listFilters client.Filters
}

type fakeContainer struct {
	docker         *fakeDocker
	createOptions  client.ContainerCreateOptions
	createdAt      time.Time
	files          map[string]*tar.Header
	state          container.ContainerState
	exitCode       int
	endedAt        time.Time
	log            []byte
	outputs        map[string][]byte
	terminated     chan struct{}
	closeTerminate sync.Once
	// started is closed once a start that is under way is over.
	started chan struct{}
}

func newFakeDocker(logDriver string) *fakeDocker {
	docker := &fakeDocker{
		logDriver:   logDriver,
		beforeCalls: map[string]func(){},
		callErrors:  map[string]error{},
		outputType:  tar.TypeReg,
		containers:  map[string]*fakeContainer{},
	}
	docker.changed = sync.NewCond(&docker.mu)
	docker.images = map[string]fakeInstaller{
		drivertest.SucceedImage + imageDigest: func(runningContainer *fakeContainer, _ <-chan struct{}) int {
			runningContainer.printLine("installing")
			runningContainer.writeOutput("url", "postgres://db")
			return 0
		},
		drivertest.FailImage + imageDigest: func(runningContainer *fakeContainer, _ <-chan struct{}) int {
			runningContainer.printLine("failing")
			runningContainer.writeOutput("partial", "half")
			return 1
		},
		drivertest.SleepImage + imageDigest: func(runningContainer *fakeContainer, terminated <-chan struct{}) int {
			runningContainer.printLine("waiting")
			<-terminated
			time.Sleep(drivertest.StopDuration)
			runningContainer.writeOutput("partial", "half")
			runningContainer.printLine("stopped")
			return 143
		},
	}
	return docker
}

// printLine adds a line to the log, in a frame of stdout as Docker does.
func (c *fakeContainer) printLine(line string) {
	c.docker.mu.Lock()
	defer c.docker.mu.Unlock()
	c.log = append(c.log, byte(stdcopy.Stdout), 0, 0, 0)
	c.log = binary.BigEndian.AppendUint32(c.log, uint32(len(line)+1))
	c.log = append(c.log, line+"\n"...)
	c.docker.changed.Broadcast()
}

func (c *fakeContainer) writeOutput(name string, value string) {
	c.docker.mu.Lock()
	defer c.docker.mu.Unlock()
	c.outputs[name] = []byte(value)
}

func (d *fakeDocker) answer(ctx context.Context, call string) error {
	if beforeCall := d.beforeCalls[call]; beforeCall != nil {
		beforeCall()
	}
	if err := d.callErrors[call]; err != nil {
		return err
	}
	return ctx.Err()
}

// findContainer is called with the lock.
func (d *fakeDocker) findContainer(containerID string) (*fakeContainer, error) {
	foundContainer, ok := d.containers[containerID]
	if !ok {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "No such container: %s", containerID)
	}
	return foundContainer, nil
}

// waitUntil is called with the lock.
func (d *fakeDocker) waitUntil(ctx context.Context, condition func() bool) error {
	defer context.AfterFunc(ctx, d.changed.Broadcast)()
	for !condition() {
		if err := ctx.Err(); err != nil {
			return err
		}
		d.changed.Wait()
	}
	return nil
}

func (d *fakeDocker) ImageInspect(ctx context.Context, imageName string, _ ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	if err := d.answer(ctx, "ImageInspect"); err != nil {
		return client.ImageInspectResult{}, err
	}
	if d.images[imageName] == nil {
		return client.ImageInspectResult{}, errdefs.Errorf(errdefs.ErrNotFound, "No such image: %s", imageName)
	}
	return client.ImageInspectResult{
		InspectResponse: image.InspectResponse{
			RepoDigests: []string{imageName},
			Config: &dockerspec.DockerOCIImageConfig{
				ImageConfig: ocispec.ImageConfig{User: d.imageUser},
			},
		},
	}, nil
}

func (d *fakeDocker) ImagePull(_ context.Context, imageName string, options client.ImagePullOptions) (client.ImagePullResponse, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.registryLogins = append(d.registryLogins, options.RegistryAuth)
	return nil, errdefs.Errorf(errdefs.ErrNotFound, "manifest for %s not found", imageName)
}

func (d *fakeDocker) ContainerCreate(ctx context.Context, options client.ContainerCreateOptions) (client.ContainerCreateResult, error) {
	if err := d.answer(ctx, "ContainerCreate"); err != nil {
		return client.ContainerCreateResult{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, otherContainer := range d.containers {
		if otherContainer.createOptions.Name == options.Name {
			return client.ContainerCreateResult{}, errdefs.Errorf(errdefs.ErrConflict, "the name %s is in use", options.Name)
		}
	}
	containerID := fmt.Sprintf("%064d", len(d.containers)+1)
	d.containers[containerID] = &fakeContainer{
		docker:        d,
		createOptions: options,
		createdAt:     time.Now(),
		files:         map[string]*tar.Header{},
		state:         container.StateCreated,
		outputs:       map[string][]byte{},
		terminated:    make(chan struct{}),
	}
	return client.ContainerCreateResult{ID: containerID}, nil
}

func (d *fakeDocker) CopyToContainer(ctx context.Context, containerID string, options client.CopyToContainerOptions) (client.CopyToContainerResult, error) {
	if err := d.answer(ctx, "CopyToContainer"); err != nil {
		return client.CopyToContainerResult{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	foundContainer, err := d.findContainer(containerID)
	if err != nil {
		return client.CopyToContainerResult{}, err
	}
	if options.CopyUIDGID {
		// Docker ignores the owners of the archive, and gives the files to the user
		// of the image. Before the version 28, it only knows a user by its name.
		userName, _, _ := strings.Cut(d.imageUser, ":")
		if _, err := strconv.Atoi(userName); err == nil {
			return client.CopyToContainerResult{}, fmt.Errorf("unable to find user %s", d.imageUser)
		}
	}
	archive := tar.NewReader(options.Content)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return client.CopyToContainerResult{}, nil
		}
		if err != nil {
			return client.CopyToContainerResult{}, err
		}
		foundContainer.files[header.Name] = header
	}
}

// startContainer starts a container a moment later, whether its client is still
// there or not. The channel is closed once it runs.
func (d *fakeDocker) startContainer(containerID string) <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	startedContainer := d.containers[containerID]
	started := make(chan struct{})
	startedContainer.started = started
	installer := d.images[startedContainer.createOptions.Config.Image]
	go func() {
		time.Sleep(5 * time.Millisecond)
		d.mu.Lock()
		startedContainer.state = container.StateRunning
		d.mu.Unlock()
		close(started)

		exitCode := installer(startedContainer, startedContainer.terminated)

		d.mu.Lock()
		defer d.mu.Unlock()
		startedContainer.state = container.StateExited
		startedContainer.exitCode = exitCode
		startedContainer.endedAt = time.Now()
		d.changed.Broadcast()
	}()
	return started
}

func (d *fakeDocker) ContainerStart(ctx context.Context, containerID string, _ client.ContainerStartOptions) (client.ContainerStartResult, error) {
	if err := d.answer(ctx, "ContainerStart"); err != nil {
		return client.ContainerStartResult{}, err
	}
	started := d.startContainer(containerID)
	if d.afterStart != nil {
		d.afterStart()
	}
	if err := ctx.Err(); err != nil {
		return client.ContainerStartResult{}, err
	}
	<-started
	return client.ContainerStartResult{}, nil
}

func (d *fakeDocker) ContainerList(ctx context.Context, options client.ContainerListOptions) (client.ContainerListResult, error) {
	if err := ctx.Err(); err != nil {
		return client.ContainerListResult{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.listFilters = options.Filters
	summaries := []container.Summary{}
	for containerID, listedContainer := range d.containers {
		hasLabels := true
		for label := range options.Filters["label"] {
			key, value, _ := strings.Cut(label, "=")
			if listedContainer.createOptions.Config.Labels[key] != value {
				hasLabels = false
			}
		}
		if !hasLabels {
			continue
		}
		summaries = append(summaries, container.Summary{
			ID:      containerID,
			Names:   []string{"/" + listedContainer.createOptions.Name},
			State:   listedContainer.state,
			Labels:  listedContainer.createOptions.Config.Labels,
			Created: listedContainer.createdAt.Unix(),
		})
	}
	return client.ContainerListResult{Items: summaries}, nil
}

// ContainerInspect waits for a start that is under way, as Docker does. Its list
// does not.
func (d *fakeDocker) ContainerInspect(_ context.Context, containerID string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	if err := d.callErrors["ContainerInspect"]; err != nil {
		return client.ContainerInspectResult{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	foundContainer, err := d.findContainer(containerID)
	if err != nil {
		return client.ContainerInspectResult{}, err
	}
	if foundContainer.started != nil {
		d.mu.Unlock()
		<-foundContainer.started
		d.mu.Lock()
	}
	return client.ContainerInspectResult{
		Container: container.InspectResponse{
			State: &container.State{
				Status:     foundContainer.state,
				ExitCode:   foundContainer.exitCode,
				FinishedAt: foundContainer.endedAt.Format(time.RFC3339Nano),
			},
		},
	}, nil
}

func (d *fakeDocker) ContainerWait(ctx context.Context, containerID string, _ client.ContainerWaitOptions) client.ContainerWaitResult {
	responses := make(chan container.WaitResponse, 1)
	waitErrors := make(chan error, 1)
	go func() {
		if err := d.callErrors["ContainerWait"]; err != nil {
			waitErrors <- err
			return
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		foundContainer, err := d.findContainer(containerID)
		if err != nil {
			waitErrors <- err
			return
		}
		err = d.waitUntil(ctx, func() bool { return foundContainer.state != container.StateRunning })
		if err != nil {
			waitErrors <- err
			return
		}
		responses <- container.WaitResponse{StatusCode: int64(foundContainer.exitCode)}
	}()
	return client.ContainerWaitResult{
		Result: responses,
		Error:  waitErrors,
	}
}

func (d *fakeDocker) ContainerStop(ctx context.Context, containerID string, _ client.ContainerStopOptions) (client.ContainerStopResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	foundContainer, err := d.findContainer(containerID)
	if err != nil {
		return client.ContainerStopResult{}, err
	}
	foundContainer.closeTerminate.Do(func() { close(foundContainer.terminated) })
	err = d.waitUntil(ctx, func() bool { return foundContainer.state != container.StateRunning })
	return client.ContainerStopResult{}, err
}

func (d *fakeDocker) ContainerRemove(_ context.Context, containerID string, _ client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.containers, containerID)
	return client.ContainerRemoveResult{}, nil
}

func (d *fakeDocker) CopyFromContainer(ctx context.Context, containerID string, options client.CopyFromContainerOptions) (client.CopyFromContainerResult, error) {
	if err := d.answer(ctx, "CopyFromContainer"); err != nil {
		return client.CopyFromContainerResult{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	foundContainer, err := d.findContainer(containerID)
	if err != nil {
		return client.CopyFromContainerResult{}, err
	}

	var content bytes.Buffer
	archive := tar.NewWriter(&content)
	if options.SourcePath == "/etc/passwd" {
		if d.passwd == "" {
			return client.CopyFromContainerResult{}, errdefs.Errorf(errdefs.ErrNotFound, "Could not find the file /etc/passwd in container %s", containerID)
		}
		err := archive.WriteHeader(&tar.Header{
			Typeflag: tar.TypeReg,
			Name:     "passwd",
			Mode:     0o644,
			Size:     int64(len(d.passwd)),
		})
		if err != nil {
			return client.CopyFromContainerResult{}, err
		}
		if _, err := io.WriteString(archive, d.passwd); err != nil {
			return client.CopyFromContainerResult{}, err
		}
		if err := archive.Close(); err != nil {
			return client.CopyFromContainerResult{}, err
		}
		return client.CopyFromContainerResult{Content: io.NopCloser(&content)}, nil
	}
	directory := path.Base(options.SourcePath)
	err = archive.WriteHeader(&tar.Header{
		Typeflag: tar.TypeDir,
		Name:     directory + "/",
		Mode:     0o755,
	})
	if err != nil {
		return client.CopyFromContainerResult{}, err
	}
	for name, value := range foundContainer.outputs {
		header := &tar.Header{
			Typeflag: d.outputType,
			Name:     path.Join(directory, name),
			Mode:     0o644,
		}
		if d.outputType != tar.TypeReg {
			header.Linkname = "/tmp/" + name
			value = nil
		}
		header.Size = int64(len(value))
		if err := archive.WriteHeader(header); err != nil {
			return client.CopyFromContainerResult{}, err
		}
		if _, err := archive.Write(value); err != nil {
			return client.CopyFromContainerResult{}, err
		}
	}
	if err := archive.Close(); err != nil {
		return client.CopyFromContainerResult{}, err
	}
	return client.CopyFromContainerResult{Content: io.NopCloser(&content)}, nil
}

// ContainerLogs refuses to read a container whose log driver is none, as Docker
// does. A container that names no log driver has that of the Docker.
func (d *fakeDocker) ContainerLogs(ctx context.Context, containerID string, options client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	if err := d.callErrors["ContainerLogs"]; err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	foundContainer, err := d.findContainer(containerID)
	if err != nil {
		return nil, err
	}
	logDriver := foundContainer.createOptions.HostConfig.LogConfig.Type
	if logDriver == "" {
		logDriver = d.logDriver
	}
	if logDriver == "none" {
		return nil, errdefs.Errorf(errdefs.ErrNotImplemented, "configured logging driver does not support reading")
	}
	if !options.Follow {
		return io.NopCloser(bytes.NewReader(foundContainer.log)), nil
	}
	return &fakeLogFollower{
		ctx:               ctx,
		followedContainer: foundContainer,
	}, nil
}

type fakeLogFollower struct {
	ctx               context.Context
	followedContainer *fakeContainer
	position          int
}

func (f *fakeLogFollower) Read(buffer []byte) (int, error) {
	docker := f.followedContainer.docker
	docker.mu.Lock()
	defer docker.mu.Unlock()
	err := docker.waitUntil(f.ctx, func() bool {
		hasMore := f.position < len(f.followedContainer.log)
		return hasMore || f.followedContainer.state != container.StateRunning
	})
	if err != nil {
		return 0, err
	}
	if f.position == len(f.followedContainer.log) {
		return 0, io.EOF
	}
	readCount := copy(buffer, f.followedContainer.log[f.position:])
	f.position += readCount
	return readCount, nil
}

func (f *fakeLogFollower) Close() error {
	return nil
}

var errConnectionReset = errors.New("read tcp 10.0.0.2:51234->10.0.0.9:2376: connection reset by peer")

// lossyDocker is a Docker whose connection drops while it starts a container. The
// connection is still down for the next request, unless it is back at once.
type lossyDocker struct {
	*fakeDocker
	isBackAtOnce bool
	isDown       atomic.Bool
}

func (d *lossyDocker) ContainerStart(_ context.Context, containerID string, _ client.ContainerStartOptions) (client.ContainerStartResult, error) {
	d.startContainer(containerID)
	d.isDown.Store(!d.isBackAtOnce)
	return client.ContainerStartResult{}, errConnectionReset
}

func (d *lossyDocker) ContainerInspect(ctx context.Context, containerID string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	if d.isDown.Swap(false) {
		return client.ContainerInspectResult{}, errConnectionReset
	}
	return d.fakeDocker.ContainerInspect(ctx, containerID, options)
}

func (d *lossyDocker) ContainerList(ctx context.Context, options client.ContainerListOptions) (client.ContainerListResult, error) {
	if d.isDown.Swap(false) {
		return client.ContainerListResult{}, errConnectionReset
	}
	return d.fakeDocker.ContainerList(ctx, options)
}
