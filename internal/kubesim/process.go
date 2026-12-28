package kubesim

import (
	"context"
	"fmt"
	"sync"
)

// Program is what an invocation image does. It returns the exit code.
type Program func(ctx context.Context, process *Process) int

// Process is an installer that runs in a pod.
type Process struct {
	// Env and Files are the environment and the files of its container.
	Env   map[string]string
	Files map[string][]byte
	// StopRequested is closed when the pod receives SIGTERM.
	StopRequested <-chan struct{}

	log *containerLog

	mu sync.Mutex
	// writtenFiles has the files that the installer wrote, by path.
	writtenFiles map[string][]byte
}

// PrintLine writes a line in the log of the installer.
func (p *Process) PrintLine(format string, args ...any) {
	p.log.writeLine(fmt.Sprintf(format, args...))
}

// WriteOutput writes a file of /cnab/app/outputs.
func (p *Process) WriteOutput(path string, content []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writtenFiles[path] = content
}
