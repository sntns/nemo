package progress

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
)

// liveTest applies events to a command, with a clock that only moves when asked.
type liveTest struct {
	command *liveCommand
	now     time.Time
}

func newLiveTest() *liveTest {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	return &liveTest{
		command: newLiveCommand(event.Event{Stack: "shop", Operation: "up"}, now),
		now:     now,
	}
}

func (l *liveTest) emit(events ...event.Event) {
	for _, e := range events {
		l.command.apply(e, l.now)
	}
}

func (l *liveTest) wait(duration time.Duration) {
	l.now = l.now.Add(duration)
}

// checkFrame compares the frame, without its styles, on a terminal of this size.
func (l *liveTest) checkFrame(t *testing.T, width, height int, expected string) {
	t.Helper()
	checkLines(t, l.command.formatFrame(width, height, l.now), expected)
}

func checkLines(t *testing.T, lines []string, expected string) {
	t.Helper()
	text := ansi.Strip(strings.Join(lines, "\n"))
	if text != strings.Trim(expected, "\n") {
		t.Errorf("expected:\n%s\ngot:\n%s", strings.Trim(expected, "\n"), text)
	}
}

func planned(nodeID, action string, serviceCount int64) event.Event {
	return event.Event{Kind: event.Plan, NodeID: nodeID, Action: event.Action(action), Total: serviceCount}
}

func step(nodeID, action string, status event.Status) event.Event {
	return event.Event{Kind: event.Step, NodeID: nodeID, Action: event.Action(action), Status: status}
}

func serviceStep(nodeID, resource string, status event.Status, text string) event.Event {
	return event.Event{Kind: event.Step, NodeID: nodeID, Resource: resource, Status: status, Text: text}
}

// planShop is the plan of a stack with a network and three installations.
func planShop() []event.Event {
	return []event.Event{
		planned("network:shop_default", "create", 0),
		planned("installation:database", "install", 1),
		planned("installation:api", "install", 2),
		planned("installation:web", "upgrade", 3),
	}
}

func TestLiveUp(t *testing.T) {
	live := newLiveTest()

	// Before the plan, the title says what the command does.
	live.emit(event.Event{Kind: event.Step, Resource: "bundle:registry.example.com/shop/api:1.4.0", Action: event.ActionRead, Status: event.Working})
	live.checkFrame(t, 80, 24, "shop · up · ⠋ reading bundle registry.example.com/shop/api:1.4.0")
	live.emit(event.Event{Kind: event.Step, Resource: "bundle:registry.example.com/shop/api:1.4.0", Action: event.ActionRead, Status: event.Done})

	live.emit(planShop()...)
	live.checkFrame(t, 80, 24, `
shop · up · 0/4 done · 4 waiting
· network shop_default  create   waiting
· database              install  waiting
· api                   install  waiting
· web                   upgrade  waiting`)

	// The services of an installation are shown when it is the only one at work.
	live.emit(
		step("network:shop_default", "create", event.Working),
		step("network:shop_default", "create", event.Done),
		step("installation:database", "install", event.Working),
		serviceStep("installation:database", "service:postgres", event.Working, "0/1 running, preparing"),
	)
	live.wait(3 * time.Second)
	live.checkFrame(t, 80, 24, `
shop · up · 1/4 done · 1 working · 2 waiting · 3s
✔ network shop_default  created
⠋ database              installing  ▰ 0/1 services ready  3s
    ◌ postgres  0/1 running, preparing
· api                   install     waiting
· web                   upgrade     waiting`)

	// With two of them, they are not.
	live.emit(
		serviceStep("installation:database", "service:postgres", event.Done, "1/1 running"),
		step("installation:database", "install", event.Done),
		step("installation:api", "install", event.Working),
		step("installation:web", "upgrade", event.Working),
		serviceStep("installation:api", "job:migrate", event.Done, "1/1 completed"),
		serviceStep("installation:api", "service:api", event.Working, "0/2 running, starting"),
	)
	live.wait(2 * time.Second)
	live.checkFrame(t, 80, 24, `
shop · up · 2/4 done · 2 working · 5s
✔ network shop_default  created
✔ database              installed   1 service               3s
⠋ api                   installing  ▰▰ 1/2 services ready   2s
⠋ web                   upgrading   ▱▱▱ 0/3 services ready  2s`)

	// The result stays on the terminal.
	live.emit(
		serviceStep("installation:api", "service:api", event.Done, "2/2 running"),
		step("installation:api", "install", event.Done),
		step("installation:web", "upgrade", event.Unchanged),
		event.Event{Kind: event.Step, Action: "up", Status: event.Done},
	)
	checkLines(t, live.command.formatResult(80), `
shop · up · 4/4 done · 5s
✔ network shop_default  created
✔ database              installed  1 service   3s
✔ api                   installed  2 services  2s
✔ web                   unchanged  3 services`)
}

func TestLiveFailure(t *testing.T) {
	live := newLiveTest()
	live.emit(planShop()...)
	live.emit(
		step("installation:database", "install", event.Working),
		event.Event{Kind: event.Log, NodeID: "installation:database", Text: "no space left on device"},
		serviceStep("installation:database", "service:postgres", event.Failed, "0/1 running: exit code 1"),
	)
	failed := step("installation:database", "install", event.Failed)
	failed.Text = "the installer exited with code 1"
	notRun := step("installation:api", "install", event.NotRun)
	notRun.Text = "database failed"
	live.wait(time.Second)
	live.emit(failed, notRun, event.Event{Kind: event.Step, Action: "up", Status: event.Failed})
	checkLines(t, live.command.formatResult(60), `
shop · up · 0/4 done · 1 failed · 3 not done · 1s
· network shop_default  not started
✖ database              install failed                   1s
    ✖ postgres  0/1 running: exit code 1
    the installer exited with code 1
    | no space left on device
· api                   not started     database failed
· web                   not started`)
}

// An installer may say why it failed: then its last lines, and its exit code, tell less.
func TestLiveFailureWithReason(t *testing.T) {
	live := newLiveTest()
	live.emit(planned("installation:api", "install", 1), step("installation:api", "install", event.Working))
	live.emit(event.Event{Kind: event.Log, NodeID: "installation:api", Text: "rendering the services"})
	failed := step("installation:api", "install", event.Failed)
	failed.Text = "the installer exited with code 1"
	failed.Reason = "the port 8080 is already used"
	// The text of this service is empty: it explains nothing.
	live.emit(serviceStep("installation:api", "service:api", event.Failed, ""))
	live.emit(failed, event.Event{Kind: event.Step, Action: "up", Status: event.Failed})
	checkLines(t, live.command.formatResult(80), `
shop · up · 0/1 done · 1 failed
✖ api  install failed
    ✖ api
    the port 8080 is already used`)
}

func TestLiveFailedServiceOfTwoInstallations(t *testing.T) {
	live := newLiveTest()
	live.emit(planned("installation:api", "install", 1), planned("installation:web", "install", 1))
	live.emit(
		step("installation:api", "install", event.Working),
		step("installation:web", "install", event.Working),
		serviceStep("installation:api", "service:api", event.Failed, "exited with code 1"),
		serviceStep("installation:web", "service:web", event.Working, "0/1 running"),
	)
	live.checkFrame(t, 80, 24, `
shop · up · 0/2 done · 2 working
⠋ api  installing  ▰ 0/1 services ready
    ✖ api  exited with code 1
⠋ web  installing  ▰ 0/1 services ready`)
}

// The line of the service has the reason already.
func TestLiveFailureOfService(t *testing.T) {
	live := newLiveTest()
	live.emit(planned("installation:web", "upgrade", 1))
	failed := step("installation:web", "upgrade", event.Failed)
	failed.Text = "service web: exited with code 4: no such page"
	live.emit(
		step("installation:web", "upgrade", event.Working),
		serviceStep("installation:web", "service:web", event.Failed, "exited with code 4: no such page"),
		failed,
		event.Event{Kind: event.Step, Action: "up", Status: event.Failed},
	)
	checkLines(t, live.command.formatResult(80), `
shop · up · 0/1 done · 1 failed
✖ web  upgrade failed
    ✖ web  exited with code 4: no such page`)
}

func TestLiveAllServices(t *testing.T) {
	live := newLiveTest()
	live.command.showAllServices = true
	live.emit(planned("installation:api", "install", 1), planned("installation:web", "upgrade", 1))
	live.emit(
		step("installation:api", "install", event.Working),
		step("installation:web", "upgrade", event.Working),
		serviceStep("installation:api", "service:api", event.Working, "0/2 running, starting"),
		serviceStep("installation:web", "service:web", event.Done, "1/1 running"),
	)
	live.checkFrame(t, 80, 24, `
shop · up · 0/2 done · 2 working
⠋ api  installing  ▰ 0/1 services ready
    ◌ api  0/2 running, starting
⠋ web  upgrading   ▰ 1/1 services ready
    ✔ web  1/1 running`)
}

// A service that needs another one restarts until it is ready: only one that goes on is shown.
func TestLiveRestartingService(t *testing.T) {
	live := newLiveTest()
	live.emit(planShop()...)
	live.emit(
		step("installation:api", "install", event.Working),
		step("installation:web", "upgrade", event.Working),
		serviceStep("installation:api", "service:api", event.Working, "0/2 running, restarting: exit code 1"),
	)
	live.wait(restartDelay - time.Second)
	live.emit(serviceStep("installation:api", "service:api", event.Working, "0/2 running, restarting: exit code 1")) // again
	if frame := strings.Join(live.command.formatFrame(80, 24, live.now), "\n"); strings.Contains(frame, "restarting") {
		t.Errorf("expected no line of the service yet, got:\n%s", frame)
	}
	live.wait(time.Second)
	expectedLine := "    ◌ api  0/2 running, restarting: exit code 1"
	if frame := ansi.Strip(strings.Join(live.command.formatFrame(80, 24, live.now), "\n")); !strings.Contains(frame, expectedLine) {
		t.Errorf("expected the line %q, got:\n%s", expectedLine, frame)
	}

	// It stays between two restarts, and goes once the service is ready.
	live.emit(serviceStep("installation:api", "service:api", event.Working, "0/2 running, starting"))
	live.wait(time.Second)
	if frame := ansi.Strip(strings.Join(live.command.formatFrame(80, 24, live.now), "\n")); !strings.Contains(frame, "    ◌ api  0/2 running, starting") {
		t.Errorf("expected the line of the service to stay, got:\n%s", frame)
	}
	live.emit(serviceStep("installation:api", "service:api", event.Done, "2/2 running"))
	if frame := ansi.Strip(strings.Join(live.command.formatFrame(80, 24, live.now), "\n")); strings.Contains(frame, "✔ api  2/2") {
		t.Errorf("expected no line of a service that is ready, got:\n%s", frame)
	}
}

func TestLiveWarnings(t *testing.T) {
	live := newLiveTest()
	live.emit(planShop()...)
	live.emit(
		event.Event{Kind: event.Warning, Text: "no installation is recorded here\n  They will be installed again."},
		event.Event{Kind: event.Warning, NodeID: "installation:api", Resource: "services.api.deploy", Text: "ignored by Compose"},
		event.Event{Kind: event.Step, Action: "up", Status: event.Canceled},
	)
	checkLines(t, live.command.formatResult(80), `
shop · up · 0/4 done · 4 not done
    warning: no installation is recorded here
      They will be installed again.
· network shop_default  not started
· database              not started
· api                   not started
    warning: services.api.deploy: ignored by Compose
· web                   not started`)
}

func TestLiveMessages(t *testing.T) {
	live := newLiveTest()
	upgrade := planned("installation:web", "upgrade", 1)
	upgrade.Text = "version 1.0.0 to 1.1.0"
	live.emit(
		upgrade,
		event.Event{Kind: event.Plan, NodeID: "installation:web", Text: "the address of the bundle changed"},
		event.Event{Kind: event.Plan, Text: "the install of api ended while nemo was not running"},
		// The plan does not have the network, because it stays.
		event.Event{Kind: event.Warning, NodeID: "network:shop_default", Text: "still used by another stack"},
		step("installation:web", "upgrade", event.Working),
		step("installation:web", "upgrade", event.Done),
		event.Event{Kind: event.Step, Action: "up", Status: event.Done},
	)
	checkLines(t, live.command.formatResult(80), `
shop · up · 1/1 done
    the install of api ended while nemo was not running
    warning: network shop_default: still used by another stack
✔ web  upgraded  1 service
    version 1.0.0 to 1.1.0
    the address of the bundle changed`)
}

// A command that moves the records, or that stops early, has no plan.
func TestLiveMessagesWithoutPlan(t *testing.T) {
	live := newLiveTest()
	move := event.Event{Kind: event.Step, Action: event.ActionMove, Resource: "records", Text: "from /home/ana/.nemo to s3://shop-records", Status: event.Working}
	live.emit(move)
	move.Status = event.Done
	live.emit(
		move,
		event.Event{Kind: event.Warning, Text: "the lock was already released"},
		event.Event{Kind: event.Step, Action: "move", Status: event.Done},
	)
	checkLines(t, live.command.formatResult(80), `
shop · up
    moved records: from /home/ana/.nemo to s3://shop-records
    warning: the lock was already released`)
}

func TestLiveWaitForLock(t *testing.T) {
	live := newLiveTest()
	live.emit(event.Event{
		Kind:     event.Step,
		Resource: "lock:shop",
		Action:   event.ActionWait,
		Status:   event.Working,
		Text:     "the stack is locked by nemo up, run by ana@laptop since 2026-12-28 10:00:00 (PID 4242), timeout 5m0s",
	})
	live.checkFrame(t, 60, 24, `
shop · up · ⠋ waiting
    the stack is locked by nemo up, run by ana@laptop since
    2026-12-28 10:00:00 (PID 4242), timeout 5m0s`)
}

// Without it, a person who types ^C sees nothing change until the installer ends.
func TestLiveStoppedInstaller(t *testing.T) {
	live := newLiveTest()
	live.emit(planned("installation:api", "install", 1))
	live.emit(
		step("installation:api", "install", event.Working),
		serviceStep("installation:api", "service:api", event.Working, "0/1 running"),
		event.Event{Kind: event.Step, NodeID: "installation:api", Resource: "installer", Action: event.ActionStop, Status: event.Working},
	)
	live.checkFrame(t, 80, 24, `
shop · up · 0/1 done · 1 working
⠋ api  installing  stopping installer
    ◌ api  0/1 running`)
}

func TestLiveMeterOfManyServices(t *testing.T) {
	live := newLiveTest()
	live.emit(planned("installation:api", "install", 20), planned("installation:web", "install", 1))
	live.emit(step("installation:api", "install", event.Working), step("installation:web", "install", event.Working))
	for index := range 10 {
		live.emit(serviceStep("installation:api", fmt.Sprintf("service:worker-%d", index), event.Done, "1/1 running"))
	}
	live.checkFrame(t, 80, 24, `
shop · up · 0/2 done · 2 working
⠋ api  installing  ▰▰▰▰▰▱▱▱▱▱ 10/20 services ready
⠋ web  installing  ▱ 0/1 services ready`)
}

// An installer pulls the images of its services before it starts them.
func TestLivePulledImage(t *testing.T) {
	live := newLiveTest()
	live.emit(planned("installation:api", "install", 1), step("installation:api", "install", event.Working))
	live.emit(event.Event{
		Kind:     event.Step,
		NodeID:   "installation:api",
		Resource: plan.NodeID(plan.KindImage, "registry.example.com/shop/api:1.4.0@sha256:"+strings.Repeat("a", 64)),
		Action:   event.ActionPull,
		Status:   event.Working,
	})
	live.checkFrame(t, 80, 24, `
shop · up · 0/1 done · 1 working
⠋ api  installing  pulling image registry.example.com/shop/api:1.4.0`)
}

func TestLiveImages(t *testing.T) {
	live := newLiveTest()
	for digit := range 3 {
		live.emit(planned(plan.LoadImageNodeID(fmt.Sprintf("registry.example.com/shop/api@sha256:%064d", digit)), "load", 0))
	}
	live.emit(planned("installation:api", "install", 1))
	first := plan.LoadImageNodeID(fmt.Sprintf("registry.example.com/shop/api@sha256:%064d", 0))
	second := plan.LoadImageNodeID(fmt.Sprintf("registry.example.com/shop/api@sha256:%064d", 1))
	third := plan.LoadImageNodeID(fmt.Sprintf("registry.example.com/shop/api@sha256:%064d", 2))
	live.emit(step(first, "load", event.Working), step(first, "load", event.Done), step(second, "load", event.Unchanged))
	live.wait(time.Second)
	live.checkFrame(t, 80, 24, `
shop · up · 0/2 done · 1 working · 1 waiting · 1s
⠋ images  loading  2/3      1s
· api     install  waiting`)

	live.emit(step(third, "load", event.Done))
	live.checkFrame(t, 80, 24, `
shop · up · 1/2 done · 1 waiting · 1s
✔ images  loaded   3 images  1s
· api     install  waiting`)
}

// One failure is enough, whatever happens to the other images.
func TestLiveFailedImage(t *testing.T) {
	live := newLiveTest()
	first := plan.LoadImageNodeID("registry.example.com/shop/api:1.4.0")
	second := plan.LoadImageNodeID("registry.example.com/shop/web:1.4.0")
	failed := step(first, "load", event.Failed)
	failed.Text = "no space left on device"
	live.emit(planned(first, "load", 0), planned(second, "load", 0))
	live.emit(failed, step(second, "load", event.Canceled), event.Event{Kind: event.Step, Action: "up", Status: event.Failed})
	checkLines(t, live.command.formatResult(80), `
shop · up · 0/1 done · 1 failed
✖ images  load failed
    registry.example.com/shop/api:1.4.0: no space left on device`)
}

func TestLiveImagesNotRun(t *testing.T) {
	live := newLiveTest()
	image := plan.LoadImageNodeID("registry.example.com/shop/api:1.4.0")
	notRun := step(image, "load", event.NotRun)
	notRun.Text = "network shop_default failed"
	live.emit(planned(image, "load", 0), notRun, event.Event{Kind: event.Step, Action: "up", Status: event.Failed})
	checkLines(t, live.command.formatResult(80), `
shop · up · 0/1 done · 1 not done
· images  not started  network shop_default failed`)
}

func TestLiveRemovedImages(t *testing.T) {
	live := newLiveTest()
	first := plan.NodeID(plan.KindImage, "registry.example.com/shop/api:1.4.0")
	second := plan.NodeID(plan.KindImage, "registry.example.com/shop/web:1.4.0")
	live.emit(planned(first, "remove", 0), planned(second, "remove", 0))
	live.emit(step(first, "remove", event.Done), step(second, "remove", event.Unchanged), event.Event{Kind: event.Step, Action: "down", Status: event.Done})
	checkLines(t, live.command.formatResult(80), `
shop · up · 1/1 done
✔ images  removed  2 images, 1 still in use`)
}

// The screen moves the cursor back over the former frame: a line that wraps, or a frame
// that is higher than the terminal, would break it.
func TestLiveFrameFitsTerminal(t *testing.T) {
	live := newLiveTest()
	for index := range 60 {
		nodeID := fmt.Sprintf("installation:application-%02d-测试", index)
		live.emit(planned(nodeID, "install", 30))
		if index < 50 {
			live.emit(step(nodeID, "install", event.Working))
		}
		if index < 45 {
			live.emit(step(nodeID, "install", event.Done))
		}
		live.emit(serviceStep(nodeID, "service:a\npi", event.Failed, "line one\nline two\t"+strings.Repeat("é", 200)))
	}
	live.emit(event.Event{Kind: event.Warning, Text: strings.Repeat("a long warning ", 20)})
	for _, size := range []struct{ width, height int }{{80, 24}, {40, 10}, {20, 5}, {200, 100}, {10, 2}} {
		lines := live.command.formatFrame(size.width, size.height, live.now)
		if len(lines) >= size.height {
			t.Errorf("%dx%d: expected fewer lines than the height, got %d", size.width, size.height, len(lines))
		}
		for _, line := range lines {
			if ansi.StringWidth(line) >= size.width || strings.ContainsAny(line, "\n\t") {
				t.Errorf("%dx%d: expected one line under the width, got %q", size.width, size.height, line)
			}
		}
	}

}

// Without enough height, those that are done or that wait are left out.
func TestLiveFrameOfLowTerminal(t *testing.T) {
	live := newLiveTest()
	for index := range 20 {
		live.emit(planned(fmt.Sprintf("installation:application-%02d", index), "install", 1))
	}
	for index := range 10 {
		live.emit(step(fmt.Sprintf("installation:application-%02d", index), "install", event.Done))
	}
	live.emit(
		event.Event{Kind: event.Warning, NodeID: "installation:application-03", Text: "ignored by Compose"},
		step("installation:application-10", "install", event.Failed),
		step("installation:application-11", "install", event.Working),
	)
	live.checkFrame(t, 80, 10, `
shop · up · 10/20 done · 1 working · 1 failed · 8 waiting
✔ application-03  installed       1 service
    warning: ignored by Compose
✖ application-10  install failed
⠋ application-11  installing      ▱ 0/1 services ready`)
}

func TestLiveScreen(t *testing.T) {
	var terminal bytes.Buffer
	screen := liveScreen{out: &terminal}
	screen.paint([]string{"one", "two"}, 80, 24)
	terminal.Reset()

	screen.paint([]string{"one", "two"}, 80, 24)
	if terminal.Len() > 0 {
		t.Errorf("expected nothing for the same frame, got %q", terminal.String())
	}
	screen.paint([]string{"three"}, 80, 24)
	if expected := ansi.CursorUp(2) + "\r" + ansi.EraseScreenBelow + "three\n"; !strings.Contains(terminal.String(), expected) {
		t.Errorf("expected %q, got %q", expected, terminal.String())
	}
	if !strings.HasSuffix(terminal.String(), ansi.ShowCursor) {
		t.Errorf("expected the cursor to be shown again, got %q", terminal.String())
	}

	// The terminal wraps the former lines when it gets narrower.
	terminal.Reset()
	screen.paint([]string{"four", "five", "six"}, 40, 24)
	if strings.Contains(terminal.String(), ansi.CursorUp(1)) {
		t.Errorf("expected a new frame below, got %q", terminal.String())
	}

	// The first lines of the former frame are out of reach when it gets lower.
	terminal.Reset()
	screen.paint([]string{"seven"}, 40, 3)
	if strings.Contains(terminal.String(), ansi.CursorUp(3)) {
		t.Errorf("expected a new frame below, got %q", terminal.String())
	}
}

func TestLivePrinter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var terminal bytes.Buffer
		printer := NewLivePrinter(&terminal, &terminal, false)
		readTerminal := func() string {
			printer.mu.Lock()
			defer printer.mu.Unlock()
			text := terminal.String()
			terminal.Reset()
			return text
		}

		// Outside of a command, an event is a line.
		printer.Emit(event.Event{Stack: "shop", Kind: event.Step, Resource: "lock:shop", Action: event.ActionWait, Status: event.Working, Text: "the stack is locked by nemo up"})
		if text := readTerminal(); !strings.Contains(text, "shop: waiting: the stack is locked by nemo up\n") {
			t.Errorf("expected a line, got %q", text)
		}

		printer.Emit(event.Event{Stack: "shop", Operation: "up", Kind: event.Step, Action: "up", Status: event.Working})
		for _, e := range planShop() {
			printer.Emit(e)
		}
		time.Sleep(refreshInterval + time.Millisecond)
		synctest.Wait()
		if text := readTerminal(); !strings.Contains(ansi.Strip(text), "shop · up · 0/4 done · 4 waiting") {
			t.Errorf("expected a frame, got %q", text)
		}

		// ssh may ask for a password during the connection: no frame may erase it.
		connection := event.Event{Stack: "shop", Kind: event.Step, Resource: "target:swarm", Action: event.ActionConnect, Status: event.Working}
		printer.Emit(connection)
		if text := readTerminal(); !strings.Contains(text, "connecting to the target") {
			t.Errorf("expected a frame before the connection, got %q", text)
		}
		time.Sleep(3 * time.Second) // the duration of the title would change
		synctest.Wait()
		if text := readTerminal(); text != "" {
			t.Errorf("expected nothing during the connection, got %q", text)
		}
		connection.Status = event.Done
		printer.Emit(connection)
		time.Sleep(refreshInterval)
		synctest.Wait()
		if text := readTerminal(); text == "" {
			t.Error("expected a frame after the connection, got nothing")
		}

		// The end of the command stops the frames: synctest fails if the goroutine stays.
		printer.Emit(event.Event{Stack: "shop", Operation: "up", Kind: event.Step, Action: "up", Status: event.Canceled})
		readTerminal()
		time.Sleep(time.Second)
		synctest.Wait()
		if text := readTerminal(); text != "" {
			t.Errorf("expected nothing after the command, got %q", text)
		}

		// A command without a plan leaves nothing.
		printer.Emit(event.Event{Stack: "shop", Operation: "status", Kind: event.Step, Action: "status", Status: event.Working})
		printer.Emit(event.Event{Stack: "shop", Operation: "status", Kind: event.Step, Resource: "target:swarm", Action: event.ActionConnect, Status: event.Working})
		printer.Emit(event.Event{Stack: "shop", Operation: "status", Kind: event.Step, Action: "status", Status: event.Done})
		text := readTerminal()
		if strings.Contains(text, ansi.CursorUp(5)) {
			t.Errorf("expected the result of the former command to stay, got %q", text)
		}
		lastFrame := text[strings.LastIndex(text, ansi.EraseScreenBelow):]
		if lastText := strings.TrimSpace(ansi.Strip(lastFrame)); lastText != "" {
			t.Errorf("expected no text at the end, got %q", lastText)
		}
	})
}
