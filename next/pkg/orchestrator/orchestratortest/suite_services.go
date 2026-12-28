package orchestratortest

import (
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/target"
)

// testServices checks the services that an orchestrator.ServiceReader returns,
// and their logs.
func testServices(t *testing.T, newHarness func(t *testing.T) Harness) {
	t.Run("ListServices", func(t *testing.T) {
		// Given services that run, and a job that succeeds, in two stacks
		harness := newHarness(t)
		harness.StartService(target.Attachment{Stack: "shop", Installation: "web", Service: "nginx"}, "listening\n", false)
		harness.StartService(target.Attachment{Stack: "shop", Installation: "api", Service: "migrate"}, "migrated\n", true)
		harness.StartService(target.Attachment{Stack: "shop", Installation: "api", Service: "api"}, "started\n", false)
		harness.StartService(target.Attachment{Stack: "blog", Installation: "blog", Service: "nginx"}, "of the blog\n", false)
		serviceReader := harness.Open("shop").(orchestrator.ServiceReader)

		// When they are ready
		var services []orchestrator.Service
		deadline := time.Now().Add(time.Minute)
		for time.Now().Before(deadline) {
			var err error
			services, err = serviceReader.ListServices(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			hasPendingService := slices.ContainsFunc(services, func(service orchestrator.Service) bool {
				isJobRunning := service.Name == "migrate" && service.State == "running"
				return !service.IsReady() || isJobRunning
			})
			if !hasPendingService {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}

		// Then those of the stack are listed, by installation and by name
		var serviceNames []string
		for _, service := range services {
			serviceNames = append(serviceNames, service.Installation+"/"+service.Name)
			if service.Running != 1 || service.Desired != 1 {
				t.Errorf("expected 1 of 1 replica of service %s, got %d of %d", service.Name, service.Running, service.Desired)
			}
			if service.State == "" {
				t.Errorf("expected a state for service %s", service.Name)
			}
		}
		expectedNames := []string{"api/api", "api/migrate", "web/nginx"}
		if !slices.Equal(serviceNames, expectedNames) {
			t.Fatalf("expected the services %q, got %q", expectedNames, serviceNames)
		}
	})

	t.Run("GetServiceLogs of two installations", func(t *testing.T) {
		harness := newHarness(t)
		harness.StartService(target.Attachment{Stack: "shop", Installation: "web", Service: "nginx"}, "of the web\n", false)
		harness.StartService(target.Attachment{Stack: "shop", Installation: "admin", Service: "nginx"}, "of the admin\n", false)
		serviceReader := harness.Open("shop").(orchestrator.ServiceReader)

		followedLogs, err := serviceReader.GetServiceLogs(t.Context(), "nginx", orchestrator.LogOptions{Follow: true})
		if err != nil {
			t.Fatal(err)
		}
		defer followedLogs.Close()
		lines := make([]byte, len("of the web\n")+len("of the admin\n"))
		if _, err := io.ReadFull(followedLogs, lines); err != nil {
			t.Fatalf("expected a line of each service, got %q and %v", lines, err)
		}
		if !strings.Contains(string(lines), "of the web\n") || !strings.Contains(string(lines), "of the admin\n") {
			t.Errorf("expected a line of each service, got %q", lines)
		}

		adminLogs, err := serviceReader.GetServiceLogs(t.Context(), "nginx", orchestrator.LogOptions{Installation: "admin"})
		if err != nil {
			t.Fatal(err)
		}
		defer adminLogs.Close()
		adminLines, err := io.ReadAll(adminLogs)
		if err != nil {
			t.Fatal(err)
		}
		if string(adminLines) != "of the admin\n" {
			t.Errorf("expected only the logs of the admin, got %q", adminLines)
		}
		_, err = serviceReader.GetServiceLogs(t.Context(), "nginx", orchestrator.LogOptions{Installation: "api"})
		if !errdefs.IsNotFound(err) {
			t.Errorf("expected an ErrNotFound for an installation without this service, got %v", err)
		}
	})

	t.Run("GetServiceLogs", func(t *testing.T) {
		harness := newHarness(t)
		harness.StartService(target.Attachment{Stack: "shop", Installation: "web", Service: "nginx"}, "one\ntwo\nthree\n", false)
		harness.StartService(target.Attachment{Stack: "blog", Installation: "blog", Service: "nginx"}, "of the blog\n", false)
		serviceReader := harness.Open("shop").(orchestrator.ServiceReader)
		allLines := "one\ntwo\nthree\n"

		followedLogs, err := serviceReader.GetServiceLogs(t.Context(), "nginx", orchestrator.LogOptions{Follow: true})
		if err != nil {
			t.Fatal(err)
		}
		defer followedLogs.Close()
		followedLines := make([]byte, len(allLines))
		if _, err := io.ReadFull(followedLogs, followedLines); err != nil {
			t.Fatalf("expected the lines of the followed logs, got %q and %v", followedLines, err)
		}
		if string(followedLines) != allLines {
			t.Errorf("expected the lines %q in the followed logs, got %q", allLines, followedLines)
		}

		logs, err := serviceReader.GetServiceLogs(t.Context(), "nginx", orchestrator.LogOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer logs.Close()
		lines, err := io.ReadAll(logs)
		if err != nil {
			t.Fatal(err)
		}
		if string(lines) != allLines {
			t.Errorf("expected the lines %q, got %q", allLines, lines)
		}

		lastLogs, err := serviceReader.GetServiceLogs(t.Context(), "nginx", orchestrator.LogOptions{Tail: "1"})
		if err != nil {
			t.Fatal(err)
		}
		defer lastLogs.Close()
		lastLines, err := io.ReadAll(lastLogs)
		if err != nil {
			t.Fatal(err)
		}
		if string(lastLines) != "three\n" {
			t.Errorf("expected only the last line, got %q", lastLines)
		}
	})
}
