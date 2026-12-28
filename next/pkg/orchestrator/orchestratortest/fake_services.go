package orchestratortest

import (
	"cmp"
	"context"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator"
)

type fakeService struct {
	stackName string
	service   orchestrator.Service
	// output is what the service has printed so far.
	output string
}

// AddService adds a service of a stack to the target, with what it has printed so
// far.
func (fake *FakeTarget) AddService(stackName string, service orchestrator.Service, output string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.services = append(fake.services, fakeService{
		stackName: stackName,
		service:   service,
		output:    output,
	})
}

// ListServices implements orchestrator.ServiceReader.
func (fake *FakeOrchestrator) ListServices(context.Context) ([]orchestrator.Service, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	var services []orchestrator.Service
	for _, addedService := range fake.services {
		if addedService.stackName == fake.stackName {
			services = append(services, addedService.service)
		}
	}
	slices.SortStableFunc(services, func(a, b orchestrator.Service) int {
		return cmp.Or(
			cmp.Compare(a.Installation, b.Installation),
			cmp.Compare(a.Name, b.Name),
		)
	})
	return services, nil
}

// GetServiceLogs implements orchestrator.ServiceReader. With Follow, the logs do not
// end by themselves.
func (fake *FakeOrchestrator) GetServiceLogs(ctx context.Context, serviceName string, options orchestrator.LogOptions) (io.ReadCloser, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	isFound := false
	output := ""
	for _, addedService := range fake.services {
		if addedService.stackName != fake.stackName || addedService.service.Name != serviceName {
			continue
		}
		if options.Installation != "" && addedService.service.Installation != options.Installation {
			continue
		}
		isFound = true
		lines := strings.SplitAfter(addedService.output, "\n")
		if lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		if options.Tail != "" && options.Tail != "all" {
			lineCount, err := strconv.Atoi(options.Tail)
			if err != nil {
				return nil, errdefs.Errorf(errdefs.ErrInvalid, "tail %s: %w", options.Tail, err)
			}
			lines = lines[max(0, len(lines)-lineCount):]
		}
		output += strings.Join(lines, "")
	}
	if !isFound {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "stack %s has no service %s", fake.stackName, serviceName)
	}

	logContext, cancel := context.WithCancel(ctx)
	reader, writer := io.Pipe()
	go func() {
		_, err := io.WriteString(writer, output)
		if err == nil && options.Follow {
			<-logContext.Done()
			err = logContext.Err()
		}
		writer.CloseWithError(err)
	}()
	return &fakeLogReader{PipeReader: reader, cancel: cancel}, nil
}

// fakeLogReader ends the followed logs when it is closed.
type fakeLogReader struct {
	*io.PipeReader
	cancel context.CancelFunc
}

func (logs *fakeLogReader) Close() error {
	logs.cancel()
	return logs.PipeReader.Close()
}
