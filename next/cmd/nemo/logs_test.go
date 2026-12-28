package main

import (
	"context"
	"testing"

	"github.com/sntns/nemo/next/pkg/orchestrator"
)

func TestLogs(t *testing.T) {
	env := newTestEnv(t)
	env.serveShopServices()
	shopFile := env.writeFile("shop.yaml", shopYAML)
	// The colours and carriage returns of a service are kept.
	const (
		postgresLog = "ready to accept connections\n"
		nginxLog    = "\x1b[32mGET\x1b[0m /\r\n50%\r100%\n"
	)
	tests := []struct {
		name     string
		args     []string
		expected string
	}{
		{
			name:     "all services",
			expected: "postgres  | " + postgresLog + "nginx     | \x1b[32mGET\x1b[0m /\r\nnginx     | 50%\r100%\n",
		},
		{
			name:     "one service",
			args:     []string{"nginx"},
			expected: "nginx  | \x1b[32mGET\x1b[0m /\r\nnginx  | 50%\r100%\n",
		},
		{
			name:     "without prefix",
			args:     []string{"nginx", "--no-log-prefix"},
			expected: nginxLog,
		},
		{
			name:     "two services with tail",
			args:     []string{"nginx", "postgres", "--no-log-prefix", "--tail", "10"},
			expected: nginxLog + postgresLog,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := append(append([]string{"logs"}, tc.args...), "-f", shopFile)
			result := env.runCommand(args...)
			assertSucceeded(t, args, result)
			if result.stdout != tc.expected || result.stderr != "" {
				t.Errorf("expected %q and an empty stderr, got %q and %q", tc.expected, result.stdout, result.stderr)
			}
		})
	}
	env.mustFail("stack shop has no service ngnix", "logs", "ngnix", "-f", shopFile)
}

func TestLogsOfInstallation(t *testing.T) {
	env := newTestEnv(t)
	env.serveShopServices()
	env.target.AddService("shop", newRunningService("database", "nginx"), "from database\n")
	shopFile := env.writeFile("shop.yaml", shopYAML)

	// Both installations have a service nginx.
	allLogs := env.mustRun("logs", "nginx", "-f", shopFile, "--no-log-prefix").stdout
	assertContains(t, allLogs, "from database\n", "50%")
	databaseLogs := env.mustRun("logs", "--installation", "database", "-f", shopFile, "--no-log-prefix").stdout
	assertContains(t, databaseLogs, "from database\n", "ready to accept connections\n")
	assertNotContains(t, databaseLogs, "50%")
	oneService := env.mustRun("logs", "nginx", "--installation", "database", "-f", shopFile, "--no-log-prefix").stdout
	if oneService != "from database\n" {
		t.Errorf("expected the logs of one service, got %q", oneService)
	}

	env.mustFail("installation web has no service postgres", "logs", "postgres", "--installation", "web", "-f", shopFile)
	env.mustFail("installation cache has no service on this target", "logs", "--installation", "cache", "-f", shopFile)
}

func TestLogsLastLineWithoutNewline(t *testing.T) {
	env := newTestEnv(t)
	env.serveShopServices()
	env.target.AddService("shop", orchestrator.Service{
		Installation: "web",
		Name:         "shell",
		State:        "running",
	}, "$ ")
	stdout := env.mustRun("logs", "shell", "-f", env.writeFile("shop.yaml", shopYAML)).stdout
	if expected := "shell  | $ \n"; stdout != expected {
		t.Errorf("expected %q, got %q", expected, stdout)
	}
}

func TestLogsFollowUntilInterrupted(t *testing.T) {
	env := newTestEnv(t)
	env.serveShopServices()
	ctx, interrupt := context.WithCancel(t.Context())
	shopFile := env.writeFile("shop.yaml", shopYAML)
	output := make(lineWriter, 8)
	exitCode := make(chan int, 1)
	go func() {
		args := []string{"logs", "--follow", "-f", shopFile}
		exitCode <- env.executeNemo(ctx, output, output, args, env.engineOptions())
	}()
	for range 3 {
		<-output
	}
	interrupt()
	// Interrupting is how a follow ends: not a failure, and nothing is printed.
	if code := <-exitCode; code != 0 || len(output) > 0 {
		t.Errorf("expected exit code 0 and no more output, got %d and %q", code, <-output)
	}
}

// lineWriter is a fake terminal that sends each write to a channel.
type lineWriter chan string

func (w lineWriter) Write(line []byte) (int, error) {
	w <- string(line)
	return len(line), nil
}
