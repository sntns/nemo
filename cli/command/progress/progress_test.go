package progress

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/sntns/nemo/cli/command/formatter"
	"github.com/sntns/nemo/pkg/progress"
)

// upEvents are the events of an up of two installations, the second failing.
func upEvents(sink progress.Sink) {
	runtime, iam := progress.About(sink, "demo/runtime"), progress.About(sink, "demo/iam")
	runtime.Emit(progress.Event{Group: progress.Installation, State: progress.Pending, Message: "install"})
	iam.Emit(progress.Event{Group: progress.Installation, State: progress.Pending, Message: "install"})
	runtime.Emit(progress.Event{Group: progress.Installation, State: progress.Working, Message: "install"})
	runtime.Emit(progress.Event{Group: progress.Images, State: progress.Working, Current: 0, Total: 2})
	runtime.Emit(progress.Event{Group: progress.Images, State: progress.Working, Current: 1, Total: 2})
	runtime.Emit(progress.Event{Group: progress.Images, State: progress.Done, Current: 2, Total: 2})
	runtime.Emit(progress.Event{Group: "volumes", Item: "demo_data", State: progress.Done, Message: "created"})
	runtime.Emit(progress.Event{Group: "networks", Item: "demo_default", State: progress.Done})
	runtime.Emit(progress.Event{Group: "services", Item: "mongo", State: progress.Working, Message: "created"})
	runtime.Emit(progress.Event{Group: "services", Item: "mongo", State: progress.Working, Current: 0, Total: 1, Message: "preparing"})
	runtime.Emit(progress.Event{Group: "services", Item: "mongo", State: progress.Working, Current: 1, Total: 1, Message: "running"})
	runtime.Emit(progress.Event{Group: "services", Item: "mongo", State: progress.Done, Message: "running"})
	runtime.Emit(progress.Event{Group: progress.Installation, State: progress.Done, Message: "install"})
	iam.Emit(progress.Event{Group: progress.Installation, State: progress.Working, Message: "install"})
	iam.Emit(progress.Event{Group: "services", Item: "edge", State: progress.Working, Current: 0, Total: 3, Message: "preparing"})
	iam.Emit(progress.Event{Group: "services", Item: "edge", State: progress.Error, Message: "No such image"})
	iam.Emit(progress.Event{Group: progress.Output, State: progress.Working, Message: "error: service edge: No such image"})
	iam.Emit(progress.Event{Group: progress.Output, State: progress.Working, Message: "panic: the installer's own failure"})
	iam.Emit(progress.Event{Group: progress.Installation, State: progress.Error, Message: "the installer exited with code 1"})
}

var durations = regexp.MustCompile(`\d+(\.\d+)?(ms|s)`)

func TestLines(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	upEvents(&lines{output: &output})
	assert.Equal(t, `runtime: install
runtime: loading 2 images
runtime: volume demo_data created
runtime: service mongo 1/1 running
runtime: installed in D · 1 service · 1 volume · 1 network
iam: install
iam: service edge failed: No such image
iam: panic: the installer's own failure
iam: install failed: the installer exited with code 1
`, durations.ReplaceAllString(output.String(), "D"), "a line for each change, none repeated")
}

func TestLive_uninstall(t *testing.T) {
	t.Parallel()
	live := &live{title: "demo"}
	web := progress.About(live, "demo/web")
	web.Emit(progress.Event{Group: progress.Installation, State: progress.Working, Message: "uninstall"})
	web.Emit(progress.Event{Group: "services", Item: "web", State: progress.Done, Message: "removed"})
	web.Emit(progress.Event{Group: "volumes", Item: "demo_data", State: progress.Warning, Message: "kept: still in use"})
	frame := durations.ReplaceAllString(ansi.Strip(strings.Join(live.render(false, 0), "\n")), "D")
	assert.Equal(t, `demo · 1 installation · 1 working

⠋ web  uninstall  ▰           1/1 services removed  D
    ! volume demo_data kept: still in use
    ✔ web  removed`, frame, "no tasks to count for a service removed, and the warning in sight")
}

func TestLive(t *testing.T) {
	t.Parallel()
	live := &live{title: "demo · swarm"}
	upEvents(live)
	frame := durations.ReplaceAllString(ansi.Strip(strings.Join(live.render(false, 0), "\n")), "D")
	assert.Equal(t, `demo · swarm · 2 installations · 1 done · 1 failed

✔ runtime  install    1 service · 1 volume · 1 network  D
✖ iam      install    the installer exited with code 1
    ✖ edge  ▱▱▱      0/3   No such image
    panic: the installer's own failure`, frame, "a line for each installation, the failed one unfolded, the installer's error said once")
}

func TestWrap(t *testing.T) {
	t.Parallel()
	line := formatter.Faint.Render("    error: service web: Bind for 0.0.0.0:8080 failed: port is already allocated")
	var plain []string
	for _, part := range wrap(line, 40) {
		plain = append(plain, ansi.Strip(part))
		assert.LessOrEqual(t, ansi.StringWidth(part), 40)
	}
	assert.Equal(t, []string{
		"    error: service web: Bind for",
		"    0.0.0.0:8080 failed: port is already",
		"    allocated",
	}, plain, "the whole error, its next lines indented as the first")
}

func TestLive_notRun(t *testing.T) {
	t.Parallel()
	live := &live{title: "demo", ended: true}
	nginx, whoami := progress.About(live, "demo/nginx"), progress.About(live, "demo/whoami")
	nginx.Emit(progress.Event{Group: progress.Installation, State: progress.Pending, Message: "install"})
	whoami.Emit(progress.Event{Group: progress.Installation, State: progress.Pending, Message: "install"})
	nginx.Emit(progress.Event{Group: progress.Installation, State: progress.Working, Message: "install"})
	nginx.Emit(progress.Event{Group: progress.Installation, State: progress.Error, Message: "the installer exited with code 1"})
	frame := ansi.Strip(strings.Join(live.render(false, 0), "\n"))
	assert.Equal(t, `demo · 2 installations · 1 failed · 1 not run

✖ nginx   install    the installer exited with code 1
· whoami  install    not run`, frame, "once up stopped, the installations it did not reach say so")
}

func TestShown(t *testing.T) {
	t.Parallel()
	failed := errors.New("demo/iam: install of demo/iam failed, see the installer's output: the installer exited with code 1")
	before := &lines{output: io.Discard}
	assert.Equal(t, failed, shown(failed, &before.mutex, &before.views), "an error the progress did not show is printed")
	after := &lines{output: io.Discard}
	upEvents(after)
	assert.ErrorAs(t, shown(failed, &after.mutex, &after.views), new(ShownError), "a failure the progress showed is not printed again")
	assert.NoError(t, shown(nil, &after.mutex, &after.views))
}

func TestLive_outputFirst(t *testing.T) {
	t.Parallel()
	live := &live{title: "demo"}
	nginx := progress.About(live, "demo/nginx")
	nginx.Emit(progress.Event{Group: progress.Installation, State: progress.Working, Message: "install"})
	nginx.Emit(progress.Event{Group: progress.Output, State: progress.Working, Message: "error: service web: port is already allocated"})
	nginx.Emit(progress.Event{Group: "services", Item: "web", State: progress.Error, Message: "port is already allocated"})
	nginx.Emit(progress.Event{Group: progress.Installation, State: progress.Error, Message: "the installer exited with code 1"})
	frame := ansi.Strip(strings.Join(live.render(false, 0), "\n"))
	assert.Equal(t, `demo · 1 installation · 1 failed

✖ nginx  install    the installer exited with code 1
    ✖ web  port is already allocated`, frame, "the service's error said once, whichever of the installer's streams came first")
}

func TestLive_fitsTheTerminal(t *testing.T) {
	t.Parallel()
	live := &live{title: "sntns-dev"}
	for _, name := range []string{"grafana", "traefik", "portal", "runtime"} {
		installation := progress.About(live, "sntns-dev/"+name)
		installation.Emit(progress.Event{Group: progress.Installation, State: progress.Working, Message: "upgrade"})
		installation.Emit(progress.Event{Group: progress.Installation, State: progress.Done, Message: "upgrade"})
	}
	iam := progress.About(live, "sntns-dev/iam")
	iam.Emit(progress.Event{Group: progress.Installation, State: progress.Working, Message: "upgrade"})
	for i := range 20 {
		state := progress.Done
		if i%4 == 0 {
			state = progress.Working
		}
		iam.Emit(progress.Event{Group: "services", Item: fmt.Sprintf("iam-%02d", i), State: state, Current: 1, Total: 1, Message: "running"})
	}
	text := func(lines []string) string { return ansi.Strip(strings.Join(lines, "\n")) }

	assert.Len(t, live.lines(80, 40), 27, "the whole frame fits")
	fitted := live.lines(80, 14)
	assert.LessOrEqual(t, len(fitted), 13, "a line under the terminal's height, for the cursor")
	assert.Contains(t, text(fitted), "iam-04", "a service at work")
	assert.NotContains(t, text(fitted), "iam-01", "a service ready, folded")
	assert.Contains(t, text(fitted), "15/20 services ready", "counted by its installation")

	assert.Contains(t, text(live.lines(80, 8)), "more", "cut at the bottom, saying so")
	live.ended = true
	assert.Len(t, live.lines(80, 14), 27, "the last frame whole")
}

// A network two installations share has a row of its own, which its
// creator's events fill; the installations' rows don't count it.
func TestLive_shared(t *testing.T) {
	t.Parallel()
	live := &live{title: "demo · swarm"}
	stack, alpha, bravo := progress.About(live, "demo"), progress.About(live, "demo/alpha"), progress.About(live, "demo/bravo")
	stack.Emit(progress.Event{Group: "networks", Item: "demo_mesh", State: progress.Pending, Message: "shared by 2 installations"})
	stack.Emit(progress.Event{Group: "networks", Item: "demo_mesh", State: progress.Warning, Message: "bravo declares it otherwise than alpha, which creates it as it declares it"})
	for _, installation := range []progress.Sink{alpha, bravo} {
		installation.Emit(progress.Event{Group: progress.Installation, State: progress.Pending, Message: "install"})
	}
	for _, installation := range []progress.Sink{alpha, bravo} {
		installation.Emit(progress.Event{Group: progress.Installation, State: progress.Working, Message: "install"})
		installation.Emit(progress.Event{Group: "networks", Item: "demo_mesh", State: progress.Done, Message: "created"})
		installation.Emit(progress.Event{Group: "services", Item: "web", State: progress.Done, Message: "running"})
		installation.Emit(progress.Event{Group: progress.Installation, State: progress.Done, Message: "install"})
	}
	stack.Emit(progress.Event{Group: "networks", Item: "demo_mesh", State: progress.Done, Message: "created"})
	frame := durations.ReplaceAllString(ansi.Strip(strings.Join(live.render(false, 0), "\n")), "D")
	assert.Equal(t, `demo · swarm · 2 installations

✔ demo_mesh  network    created · shared by 2 installations
    ! bravo declares it otherwise than alpha, which creates it as it declares it
✔ alpha      install    1 service  D
✔ bravo      install    1 service  D`, frame)

	var output bytes.Buffer
	lines := &lines{output: &output}
	lines.Emit(progress.Event{Installation: "demo", Group: "networks", Item: "demo_mesh", State: progress.Pending, Message: "shared by 2 installations"})
	lines.Emit(progress.Event{Installation: "demo/alpha", Group: "networks", Item: "demo_mesh", State: progress.Done, Message: "created"})
	lines.Emit(progress.Event{Installation: "demo", Group: "networks", Item: "demo_mesh", State: progress.Done, Message: "created"})
	assert.Equal(t, "demo_mesh: network created · shared by 2 installations\n", output.String(), "said once, on its own line")
}

// With several installations at work, each is one line, its services left
// to its meter but for those in trouble, restarting for troubleDelay; all
// unfolds them. The durations line up.
func TestLive_compact(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		events := func(sink progress.Sink) {
			runtime, traefik := progress.About(sink, "demo/runtime"), progress.About(sink, "demo/traefik")
			for _, installation := range []progress.Sink{runtime, traefik} {
				installation.Emit(progress.Event{Group: progress.Installation, State: progress.Working, Message: "install"})
			}
			runtime.Emit(progress.Event{Group: "services", Item: "mongo", State: progress.Working, Current: 0, Total: 1, Message: "restarting: task: non-zero exit (1)"})
			runtime.Emit(progress.Event{Group: "services", Item: "nats", State: progress.Done, Current: 1, Total: 1, Message: "running"})
			traefik.Emit(progress.Event{Group: "services", Item: "gateway", State: progress.Working, Current: 1, Total: 1, Message: "verifying"})
		}
		compact := &live{title: "demo"}
		events(compact)
		time.Sleep(troubleDelay)
		frame := durations.ReplaceAllString(ansi.Strip(strings.Join(compact.render(false, 0), "\n")), "D")
		assert.Equal(t, `demo · 2 installations · 2 working

⠋ runtime  install    ▰▰          1/2 services ready  D
    ◌ mongo  ▱        0/1   restarting: task: non-zero exit (1)
⠋ traefik  install    ▰           0/1 services ready  D`, frame, "one line each, but the service in trouble")
		raw := compact.render(false, 0)
		assert.Contains(t, raw[2], formatter.Green.Render("▰")+formatter.Yellow.Render("▰"), "a square a service, the color of its line: nats ready, mongo on its way")
		assert.Contains(t, raw[4], formatter.Cyan.Render("▰"), "gateway verified")

		full := &live{title: "demo", all: true}
		events(full)
		frame = durations.ReplaceAllString(ansi.Strip(strings.Join(full.render(false, 0), "\n")), "D")
		assert.Equal(t, `demo · 2 installations · 2 working

⠋ runtime  install    ▰▰          1/2 services ready  D
    ◌ mongo    ▱        0/1   restarting: task: non-zero exit (1)
    ✔ nats     ▰        1/1   running
⠋ traefik  install    ▰           0/1 services ready  D
    ◌ gateway  ▰        1/1   verifying`, frame, "every service, their names lined up")
	})
}

// A meter has a square for each service, up to ten, else each its share of
// them, one at least for any state; those not there yet are empty.
func TestMeter(t *testing.T) {
	t.Parallel()
	styles := []lipgloss.Style{formatter.Green, formatter.Cyan, formatter.Yellow, formatter.Red, formatter.Faint}
	text, _ := meter([]int{2, 1, 1, 0, 1}, styles)
	assert.Equal(t, "▰▰▰▰▱     ", text, "five services, five squares")
	text, _ = meter([]int{20, 0, 11, 1, 0}, styles)
	assert.Equal(t, "▰▰▰▰▰▰▰▰▰▰", text, "thirty-two, ten squares")
	assert.Equal(t, []int{5, 0, 4, 1, 0}, shares([]int{20, 0, 11, 1, 0}, 32), "the one that failed keeps a square")

	view := &installationView{action: "install", expected: 5, tasks: map[string]progress.Event{"nats": {State: progress.Done}}, services: []string{"nats"}}
	text, _ = doing(view)
	assert.Equal(t, "▰▱▱▱▱       1/5 services ready", text, "the services not there yet count from the start")
}

// A service restarting unfolds once it has been at it for 15 seconds, and
// stays: the restarts of a service waiting for what it needs are left to
// the meter. Its line keeps to the terminal's width while redrawn.
func TestLive_troubleUnfoldsLate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		live := &live{title: "demo"}
		runtime, traefik := progress.About(live, "demo/runtime"), progress.About(live, "demo/traefik")
		for _, installation := range []progress.Sink{runtime, traefik} {
			installation.Emit(progress.Event{Group: progress.Installation, State: progress.Working, Message: "install"})
		}
		restarting := progress.Event{Group: "services", Item: "mongo", State: progress.Working, Current: 0, Total: 1,
			Message: "restarting: task: non-zero exit (1): " + strings.Repeat("dial tcp mongo:27017: connection refused, ", 3)}
		running := progress.Event{Group: "services", Item: "mongo", State: progress.Working, Current: 1, Total: 1, Message: "running"}
		frame := func() string { return ansi.Strip(strings.Join(live.lines(80, 0), "\n")) }

		runtime.Emit(restarting)
		time.Sleep(10 * time.Second)
		assert.NotContains(t, frame(), "mongo", "restarting for 10 seconds")
		runtime.Emit(running)
		time.Sleep(10 * time.Second)
		runtime.Emit(restarting)
		time.Sleep(10 * time.Second)
		assert.NotContains(t, frame(), "mongo", "restarting again for 10 seconds, after it ran")

		time.Sleep(5 * time.Second)
		lines := live.lines(80, 0)
		assert.Contains(t, frame(), "◌ mongo", "restarting for 15 seconds")
		assert.Len(t, lines, 5, "the title, a blank line, two installations and mongo on one line")
		for _, line := range lines {
			assert.LessOrEqual(t, ansi.StringWidth(line), 79, "one line, cut: %q", ansi.Strip(line))
		}
		live.ended = true
		assert.Greater(t, len(live.lines(80, 0)), len(lines), "the last frame whole")
		live.ended = false

		runtime.Emit(running)
		assert.Contains(t, frame(), "◌ mongo", "still shown once it runs")
	})
}

// While the stack is planned, the title says the step, a spinner before it;
// then it counts the installations. Elsewhere, a line a step.
func TestLive_planning(t *testing.T) {
	t.Parallel()
	step := func(message string, current, total int64) progress.Event {
		return progress.Event{Installation: "demo", Group: progress.Plan, State: progress.Working, Message: message, Current: current, Total: total}
	}
	done := progress.Event{Installation: "demo", Group: progress.Plan, State: progress.Done}
	live := &live{title: "demo · swarm"}
	title := func() string { return ansi.Strip(live.render(false, 0)[0]) }

	live.Emit(step("loading bundles", 7, 20))
	assert.Equal(t, "demo · swarm · ⠋ loading bundles 7/20", title())
	assert.Empty(t, live.views.ordered, "no row")
	live.Emit(step("reading the records", 0, 0))
	assert.Equal(t, "demo · swarm · ⠋ reading the records", title())
	live.Emit(done)
	assert.Equal(t, "demo · swarm · 0 installations", title())
	live.Emit(step("loading bundles", 1, 2))
	live.ended = true
	assert.Equal(t, "demo · swarm · 0 installations", title(), "no spinner on the last frame")

	var output bytes.Buffer
	lines := &lines{output: &output}
	for _, event := range []progress.Event{step("loading bundles", 1, 2), step("loading bundles", 2, 2), step("reading the records", 0, 0), done} {
		lines.Emit(event)
	}
	assert.Equal(t, "demo: loading bundles\ndemo: reading the records\n", output.String())
}
