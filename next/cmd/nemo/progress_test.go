package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/engine/enginetest"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/file"
)

// terminalSession runs commands as a user would, against a target that takes as
// long as a real one.
type terminalSession struct {
	*testEnv
	tape *enginetest.Tape
	// recordEvents records the events of the engine rather than the screen.
	recordEvents bool
}

// The lines that the installers print.
const (
	progressLineStarting  = `{"kind":"service","id":"NAME","status":"working","text":"0/2 replicas"}`
	progressLineHalfReady = `{"kind":"service","id":"NAME","status":"working","text":"1/2 replicas"}`
	progressLineReady     = `{"kind":"service","id":"NAME","status":"done","text":"2/2 replicas"}`
	progressLineUnchanged = `{"kind":"unchanged"}`
	progressLineCrash     = `{"kind":"service","id":"NAME","status":"failed","error":"shop_database.1 exited with 1: could not write to /var/lib/postgresql/data: No space left on device"}`
)

// maxSilence is how long the screen may show nothing new while a command runs.
const maxSilence = 15 * time.Second

func newTerminalSession(t *testing.T, recordEvents bool) *terminalSession {
	time.Sleep(time.Until(time.Date(2026, 12, 22, 12, 3, 0, 0, time.Local)))
	env := newTestEnv(t)
	env.clock = time.Now
	session := &terminalSession{
		testEnv:      env,
		tape:         enginetest.NewTape(),
		recordEvents: recordEvents,
	}
	for _, installation := range []string{"database", "api", "web"} {
		lines := []string{"rendering the services", progressLineStarting, progressLineHalfReady, progressLineReady}
		session.setInstaller(installation, 10*time.Second, lines, driver.Exit{})
	}
	return session
}

// setInstaller sets what an installation's image does. Its status is quick.
func (s *terminalSession) setInstaller(installation string, lineDelay time.Duration, lines []string, exit driver.Exit) {
	install := enginetest.NewInstallerProgram(lineDelay, lines, exit)
	s.handleInstaller(installation, func(ctx context.Context, op driver.Operation, events event.Sink) driver.Exit {
		if op.Action == "io.cnab.status" {
			time.Sleep(8 * time.Second)
			return s.getStatusExit(installation)
		}
		installerExit := install(ctx, op, events)
		if installation == "database" && installerExit.Code == 0 {
			installerExit.Outputs = map[string][]byte{"url": []byte("postgres://shop_database:5432")}
		}
		return installerExit
	})
}

func (s *terminalSession) engineOptions() []engine.Option {
	plugins := enginetest.Plugins(&s.registry, s.driver, s.target)
	return append(s.testEnv.engineOptions(), engine.WithPlugins(s.tape.Plugins(plugins)))
}

// runCommand runs one command line, or the engine call behind it when events are
// recorded.
func (s *terminalSession) runCommand(ctx context.Context, args ...string) {
	s.t.Helper()
	s.tape.Rewind()
	screen := s.tape.Screen(&strings.Builder{})
	if s.recordEvents {
		// Some journeys end with an error on purpose.
		if err := s.callEngine(ctx, args); err != nil {
			s.t.Log(err)
		}
	} else {
		s.executeNemo(ctx, screen, screen, args, s.engineOptions())
	}
	s.checkOutput("$ nemo " + strings.ReplaceAll(strings.Join(args, " "), s.dir+"/", ""))
}

// checkOutput checks what a command reported, and prints it when NEMO_JOURNEYS
// is set.
func (s *terminalSession) checkOutput(commandLine string) {
	s.t.Helper()
	if s.recordEvents {
		if err := enginetest.CheckStream(s.tape.Events()); err != nil {
			s.t.Error(err)
		}
	}
	silences := s.tape.ListSilences()
	for _, silence := range silences {
		if !s.recordEvents && silence.Lasted > maxSilence {
			s.t.Errorf("%s: expected no silence over %s, got %s", commandLine, maxSilence, silence)
		}
	}
	if os.Getenv("NEMO_JOURNEYS") == "" {
		return
	}
	fmt.Printf("%s\n%s", commandLine, s.tape)
	for _, silence := range silences {
		fmt.Println("   SILENCE", silence)
	}
	fmt.Println()
}

func (s *terminalSession) callEngine(ctx context.Context, args []string) error {
	nemoEngine, err := engine.New(append(s.engineOptions(), engine.WithHome(s.home), engine.WithEvents(s.tape))...)
	if err != nil {
		return err
	}
	stackManifest, err := manifest.Load(args[slices.Index(args, "-f")+1])
	if err != nil {
		return err
	}
	stack := engine.Stack{Manifest: stackManifest}
	switch args[0] {
	case "up":
		_, err = nemoEngine.Up(ctx, stack, engine.UpOptions{})
	case "down":
		_, err = nemoEngine.Down(ctx, stack, engine.DownOptions{RemoveVolumes: slices.Contains(args, "-v")})
	case "installation":
		_, err = nemoEngine.Invoke(ctx, stack, args[4], args[5], engine.InvokeOptions{})
	}
	return err
}

func playFirstUp(s *terminalSession, shopFile string) {
	s.runCommand(s.t.Context(), "up", "-f", shopFile)
}

func playUnchangedUp(s *terminalSession, shopFile string) {
	s.runCommand(s.t.Context(), "up", "-f", shopFile)
	for _, installation := range []string{"database", "api", "web"} {
		s.setInstaller(installation, 2*time.Second, []string{"rendering the services", progressLineUnchanged}, driver.Exit{})
	}
	s.runCommand(s.t.Context(), "up", "-f", shopFile)
}

func playFailedUp(s *terminalSession, shopFile string) {
	lines := []string{"rendering the services", progressLineStarting, progressLineCrash}
	exit := driver.Exit{Code: 1, Message: "the installer exited with code 1"}
	s.setInstaller("database", 10*time.Second, lines, exit)
	s.runCommand(s.t.Context(), "up", "-f", shopFile)
}

func playDroppedInstallation(s *terminalSession, shopFile string) {
	s.runCommand(s.t.Context(), "up", "-f", shopFile)
	s.writeFile("shop.yaml", strings.Replace(shopYAML, webYAML, "", 1))
	s.runCommand(s.t.Context(), "up", "-f", shopFile)
}

func playDownVolumes(s *terminalSession, shopFile string) {
	s.runCommand(s.t.Context(), "up", "-f", shopFile)
	s.runCommand(s.t.Context(), "down", "-f", shopFile, "-v")
}

func playBundleAction(s *terminalSession, shopFile string) {
	s.runCommand(s.t.Context(), "up", "-f", shopFile)
	s.runCommand(s.t.Context(), "installation", "invoke", "-f", shopFile, "database", "io.cnab.status")
}

func playLockedUp(s *terminalSession, shopFile string) {
	recordsStore := file.New(filepath.Join(s.home, "shop", "records"))
	lockID, err := recordsStore.Lock(s.t.Context(), records.LockInfo{
		ID:        "01JHOLDER",
		Operation: "up",
		Who:       "ana@mac",
		PID:       4211,
		Created:   time.Now(),
	})
	if err != nil {
		s.t.Fatal(err)
	}
	go func() {
		time.Sleep(50 * time.Second)
		_ = recordsStore.Unlock(context.Background(), lockID)
	}()
	s.runCommand(s.t.Context(), "up", "-f", shopFile)
}

// playUpAfterKill puts back the home as it was while api was installing, as if
// nemo had been killed then.
func playUpAfterKill(s *terminalSession, shopFile string) {
	var killedOperation driver.Operation
	killedHome := filepath.Join(s.dir, "killed")
	install := enginetest.NewInstallerProgram(time.Second, []string{progressLineStarting}, driver.Exit{})
	s.handleInstaller("api", func(ctx context.Context, op driver.Operation, events event.Sink) driver.Exit {
		if killedOperation.RunID == "" {
			killedOperation = op
			// The start of the run is recorded meanwhile.
			time.Sleep(time.Millisecond)
			if err := os.CopyFS(killedHome, os.DirFS(s.home)); err != nil {
				s.t.Error(err)
			}
		}
		return install(ctx, op, events)
	})
	s.runCommand(s.t.Context(), "up", "-f", shopFile)

	if err := os.RemoveAll(s.home); err != nil {
		s.t.Fatal(err)
	}
	if err := os.Rename(killedHome, s.home); err != nil {
		s.t.Fatal(err)
	}
	s.driver.AddRunObject(driver.RunObject{
		RunReference: killedOperation.RunReference,
		Action:       killedOperation.Action,
		Modifies:     true,
		State:        driver.StateExited,
		CreatedAt:    time.Now(),
		EndedAt:      time.Now(),
	}, driver.Exit{})
	s.runCommand(s.t.Context(), "up", "-f", shopFile)
}

func playInterruptedUp(s *terminalSession, shopFile string) {
	ctx, cancel := context.WithTimeout(s.t.Context(), 45*time.Second)
	defer cancel()
	s.runCommand(ctx, "up", "-f", shopFile)
}

// No command leaves the user without news. NEMO_JOURNEYS=1 prints the screens.
func TestProgress(t *testing.T) {
	tests := []struct {
		name string
		play func(*terminalSession, string)
	}{
		{
			name: "a first up of three bundles with a dependency",
			play: playFirstUp,
		},
		{
			name: "an up with nothing to change",
			play: playUnchangedUp,
		},
		{
			name: "an up where one installer fails",
			play: playFailedUp,
		},
		{
			name: "an up that drops an installation",
			play: playDroppedInstallation,
		},
		{
			name: "a down -v",
			play: playDownVolumes,
		},
		{
			name: "an action of a bundle's own",
			play: playBundleAction,
		},
		{
			name: "an up while another command holds the lock",
			play: playLockedUp,
		},
		{
			name: "an up after a killed one",
			play: playUpAfterKill,
		},
		{
			name: "Ctrl-C in the middle",
			play: playInterruptedUp,
		},
	}
	for i, tc := range tests {
		for _, recordEvents := range []bool{true, false} {
			mode := "screen"
			if recordEvents {
				mode = "events"
			}
			t.Run(fmt.Sprintf("%02d %s: %s", i+1, tc.name, mode), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					if os.Getenv("NEMO_JOURNEYS") != "" {
						fmt.Printf("## %s: %s\n\n", tc.name, mode)
					}
					session := newTerminalSession(t, recordEvents)
					tc.play(session, session.writeFile("shop.yaml", shopYAML))
				})
			})
		}
	}
}
