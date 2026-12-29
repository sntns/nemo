package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/pkg/bundle"
	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/driver/drivertest"
	"github.com/sntns/nemo/pkg/engine"
	"github.com/sntns/nemo/pkg/engine/enginetest"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/pkg/plugin"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/records/s3"
	"github.com/sntns/nemo/pkg/records/s3/s3fake"
	"github.com/sntns/nemo/pkg/target"
)

const shopYAML = `schemaVersion: 1
name: shop
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
target:
  orchestrator: swarm
credentials:
  - {name: tls-key, source: {env: SHOP_TLS_KEY}}
installations:
  - name: database
    bundle: {version: 16.2.0}
  - name: api
    bundle: {version: 1.4.0}
    parameters: {log-level: info}
  - name: web
    bundle: {version: 1.4.0}
`

const legacyYAML = `  - name: legacy
    bundle: {repository: vendor.example.com/legacy, version: 2.3.0}
    credentials: [{name: vendor-token, source: {env: VENDOR_TOKEN}}]
`

const nemoVersion = "0.22.0"

// testEnv is the home, registry, driver, target and bucket of a test.
type testEnv struct {
	t      *testing.T
	dir    string
	home   string
	driver *drivertest.FakeDriver
	target *orchestratortest.FakeTarget
	// targetError is the error of a connection to the target, or nil.
	targetError error
	// targetsByHost replaces target for the tests whose manifests give several hosts.
	targetsByHost map[string]*orchestratortest.FakeTarget
	registry      enginetest.Registry
	// bundleFactory replaces the registry for the tests that need real bundles.
	bundleFactory bundle.Factory
	bucket        *s3fake.Bucket
	// stdin is what the person types. It is empty, and no terminal, by default.
	stdin io.Reader
	// beforeLastAnswer runs before the last answer of a person, while the editor is open.
	beforeLastAnswer func()
	clock            func() time.Time

	mu       sync.Mutex
	statuses map[string]string
}

type commandResult struct {
	stdout string
	stderr string
	failed bool
}

var transcripts struct {
	sync.Mutex
	strings.Builder
}

func TestMain(m *testing.M) {
	// The runtime starts to listen to the signals at the first Notify, which cannot be in a
	// synctest bubble.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)
	signal.Stop(signals)

	code := m.Run()
	if path := os.Getenv("NEMO_TRANSCRIPTS"); path != "" {
		if err := os.WriteFile(path, []byte(transcripts.String()), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}
	os.Exit(code)
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	env := &testEnv{
		t:      t,
		dir:    dir,
		home:   filepath.Join(dir, "home"),
		driver: drivertest.NewFakeDriver(),
		target: orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "k2x9"}),
		bucket: s3fake.New(),
		stdin:  strings.NewReader(""),
		clock:  func() time.Time { return time.Date(2026, 12, 22, 12, 3, 4, 0, time.UTC) },
		statuses: map[string]string{
			"database": "Ready",
			"web":      "Ready",
		},
	}
	t.Setenv("SHOP_TLS_KEY", "s3cr3t-tls")
	env.pushShopBundles()
	env.handleShopInstallers()
	return env
}

func (env *testEnv) pushShopBundles() {
	env.t.Helper()
	textType := map[string]any{"type": "string"}
	statusOutput := map[string]any{
		"definition": "text",
		"path":       "/cnab/app/outputs/status",
		"applyTo":    []any{"io.cnab.status"},
	}
	statusAction := map[string]any{"io.cnab.status": map[string]any{"modifies": false}}
	env.pushBundle("docker://registry.example.com/shop/database", "16.2.0", map[string]any{
		"definitions": map[string]any{"text": textType},
		"actions":     statusAction,
		"outputs": map[string]any{
			"url": map[string]any{
				"definition": "text",
				"path":       "/cnab/app/outputs/url",
				"applyTo":    []any{"install", "upgrade"},
			},
			"status": statusOutput,
		},
	})
	env.pushBundle("docker://registry.example.com/shop/api", "1.4.0", map[string]any{
		"definitions": map[string]any{
			"text":  textType,
			"level": map[string]any{"type": "string", "default": "warn"},
		},
		"parameters": map[string]any{
			"log-level": map[string]any{"definition": "level", "destination": map[string]any{"env": "LOG_LEVEL"}},
			"db-url": map[string]any{
				"definition":  "text",
				"destination": map[string]any{"env": "DB_URL"},
				"applyTo":     []any{"install", "upgrade"},
			},
		},
		"custom": map[string]any{
			"io.cnab.dependencies": map[string]any{"requires": map[string]any{"db": map[string]any{"bundle": "registry.example.com/shop/database"}}},
			"io.cnab.parameter-sources": map[string]any{"db-url": map[string]any{
				"priority": []any{"dependencies.output"},
				"sources":  map[string]any{"dependencies.output": map[string]any{"dependency": "db", "name": "url"}},
			}},
		},
	})
	env.pushBundle("docker://registry.example.com/shop/web", "1.4.0", map[string]any{
		"definitions": map[string]any{"text": textType},
		"actions":     statusAction,
		"credentials": map[string]any{"tls-key": map[string]any{"env": "TLS_KEY", "required": true}},
		"outputs":     map[string]any{"status": statusOutput},
	})
	env.pushBundle("docker://vendor.example.com/legacy", "2.3.0", map[string]any{
		"credentials": map[string]any{"vendor-token": map[string]any{
			"env":      "VENDOR_TOKEN",
			"required": true,
			"applyTo":  []any{"uninstall"},
		}},
	})
	env.pushBundle(env.addonAddress(), "1.0.0", map[string]any{})
}

func (env *testEnv) handleShopInstallers() {
	env.handleInstaller("database", func(_ context.Context, op driver.Operation, events event.Sink) driver.Exit {
		if op.Action == "io.cnab.status" {
			return env.getStatusExit("database")
		}
		if op.Action == "upgrade" {
			events.Emit(event.Event{Kind: event.Log, Text: progressLineUnchanged})
		}
		return driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")}}
	})
	env.handleInstaller("web", func(_ context.Context, op driver.Operation, _ event.Sink) driver.Exit {
		if op.Action == "io.cnab.status" {
			return env.getStatusExit("web")
		}
		return driver.Exit{}
	})
	for _, name := range []string{"api", "legacy", "addon"} {
		env.handleInstaller(name, succeedInstaller)
	}
}

func succeedInstaller(context.Context, driver.Operation, event.Sink) driver.Exit {
	return driver.Exit{}
}

func (env *testEnv) addonAddress() string { return "oci:" + filepath.Join(env.dir, "addon.oci") }

func (env *testEnv) getStatusExit(installation string) driver.Exit {
	env.mu.Lock()
	defer env.mu.Unlock()
	status := `{"status":"` + env.statuses[installation] + `","message":"shop_` + installation + `"}`
	return driver.Exit{Outputs: map[string][]byte{"status": []byte(status)}}
}

func (env *testEnv) handleInstaller(name string, behaviour drivertest.Program) {
	env.driver.RegisterProgram("registry.example.com/installers/"+name+":1", behaviour)
}

func (env *testEnv) pushBundle(repository, version string, document map[string]any) {
	env.t.Helper()
	name := strings.TrimSuffix(filepath.Base(repository), ".oci")
	document = maps.Clone(document)
	document["schemaVersion"] = "1.2.0"
	document["name"] = name
	document["version"] = version
	document["invocationImages"] = []any{map[string]any{"imageType": "docker", "image": "registry.example.com/installers/" + name + ":1"}}
	// The legacy bundle stays one that nemo did not build.
	if name != "legacy" {
		custom, _ := document["custom"].(map[string]any)
		custom = maps.Clone(custom)
		if custom == nil {
			custom = map[string]any{}
		}
		custom["io.nemo.contract"] = 2
		custom["io.nemo.compose"] = map[string]any{
			"schemaVersion": "1.0.0",
			"compose":       []any{map[string]any{"config": map[string]any{"services": getBundleServices(name)}}},
		}
		document["custom"] = custom

		definitions, _ := document["definitions"].(map[string]any)
		definitions = maps.Clone(definitions)
		if definitions == nil {
			definitions = map[string]any{}
		}
		definitions["nemo-orchestrator"] = map[string]any{"type": "string"}
		document["definitions"] = definitions
		parameters, _ := document["parameters"].(map[string]any)
		parameters = maps.Clone(parameters)
		if parameters == nil {
			parameters = map[string]any{}
		}
		parameters["nemo-orchestrator"] = map[string]any{
			"definition":  "nemo-orchestrator",
			"destination": map[string]any{"env": "NEMO_ORCHESTRATOR"},
		}
		document["parameters"] = parameters
	}
	data, err := json.Marshal(document)
	if err != nil {
		env.t.Fatal(err)
	}
	address := repository
	if strings.HasPrefix(repository, "docker://") {
		address += ":" + version
	}
	env.registry.Push(address, fmt.Sprintf("sha256:%x", sha256.Sum256(data)), data)
}

// getBundleServices returns the compose services that a bundle declares.
func getBundleServices(bundleName string) map[string]any {
	serviceNames, ok := map[string][]string{
		"database": {"postgres"},
		"web":      {"nginx"},
	}[bundleName]
	if !ok {
		serviceNames = []string{bundleName}
	}
	if slices.Contains(largeInstallations, bundleName) {
		serviceNames = nil
		for _, suffix := range largeServices {
			serviceNames = append(serviceNames, bundleName+"_"+suffix)
		}
	}
	services := map[string]any{}
	for _, serviceName := range serviceNames {
		services[serviceName] = map[string]any{"image": serviceName}
	}
	return services
}

func (env *testEnv) writeFile(name, content string) string {
	env.t.Helper()
	path := filepath.Join(env.dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		env.t.Fatal(err)
	}
	return path
}

func (env *testEnv) engineOptions() []engine.Option {
	plugins := enginetest.Plugins(&env.registry, env.driver, env.target, "kubernetes")
	if env.bundleFactory != nil {
		plugins.Bundles = env.bundleFactory
	}
	if env.targetError != nil {
		plugins.Orchestrators["swarm"] = func(config plugin.Config) (orchestrator.Orchestrator, error) {
			return unreachableOrchestrator{
				FakeOrchestrator: env.target.OpenStack(config.Stack),
				connectionError:  env.targetError,
			}, nil
		}
	}
	if env.targetsByHost != nil {
		plugins.Orchestrators["swarm"] = func(config plugin.Config) (orchestrator.Orchestrator, error) {
			hostTarget := env.targetsByHost[config.Endpoint.Host]
			if hostTarget == nil {
				return nil, fmt.Errorf("no target at %q", config.Endpoint.Host)
			}
			return hostTarget.Open(config)
		}
	}
	plugins.Records[s3.Scheme] = func(location records.Location) (records.Store, error) {
		return s3.New(env.bucket, location.URL.Host, strings.Trim(location.URL.Path, "/")), nil
	}
	return []engine.Option{
		engine.WithPlugins(plugins),
		engine.WithClock(env.clock),
	}
}

// unreachableOrchestrator is an orchestrator whose target does not answer.
type unreachableOrchestrator struct {
	*orchestratortest.FakeOrchestrator
	connectionError error
}

func (o unreachableOrchestrator) GetIdentity(context.Context) (target.Identity, error) {
	return target.Identity{}, o.connectionError
}

func newRunningService(installation, name string) orchestrator.Service {
	return orchestrator.Service{
		Installation: installation,
		Name:         name,
		State:        "running",
		Running:      1,
		Desired:      1,
	}
}

// serveServices puts services on the target, without logs.
func (env *testEnv) serveServices(services ...orchestrator.Service) {
	for _, service := range services {
		env.target.AddService("shop", service, "")
	}
}

// A large stack has twenty installations of five services each.
var (
	largeInstallations = strings.Fields("accounts billing cart catalog delivery discounts emails events gateway invoices ledger messages metrics orders payments pictures reviews search stock users")
	largeServices      = []string{"api", "jobs", "cache", "store", "proxy"}
)

// createLargeStack writes the manifest of a large stack, serves its services and
// returns the path of the manifest. All installations depend on ledger.
func (env *testEnv) createLargeStack() string {
	env.t.Helper()
	var content strings.Builder
	header, _, _ := strings.Cut(shopYAML, "credentials:")
	content.WriteString(header + "installations:\n")
	for _, installation := range largeInstallations {
		env.pushBundle("docker://registry.example.com/shop/"+installation, "1.4.0", newDependentBundle("ledger", installation))
		env.handleInstaller(installation, func(context.Context, driver.Operation, event.Sink) driver.Exit {
			return driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://" + installation)}}
		})
		content.WriteString("  - {name: " + installation + ", bundle: {version: 1.4.0}}\n")
		for _, suffix := range largeServices {
			env.serveServices(orchestrator.Service{
				Installation: installation,
				Name:         installation + "_" + suffix,
				State:        "running",
				Running:      2,
				Desired:      2,
			})
		}
	}
	return env.writeFile("shop.yaml", content.String())
}

// newDependentBundle returns the bundle.json of name: it has the url output when
// name is the dependency, and takes that output otherwise.
func newDependentBundle(dependency, name string) map[string]any {
	document := map[string]any{"definitions": map[string]any{"text": map[string]any{"type": "string"}}}
	if name == dependency {
		document["outputs"] = map[string]any{"url": map[string]any{
			"definition": "text",
			"path":       "/cnab/app/outputs/url",
			"applyTo":    []any{"install", "upgrade"},
		}}
		return document
	}
	document["parameters"] = map[string]any{
		"db-url": map[string]any{
			"definition":  "text",
			"destination": map[string]any{"env": "DB_URL"},
			"applyTo":     []any{"install", "upgrade"},
		},
		"log-level": map[string]any{"definition": "text", "destination": map[string]any{"env": "LOG_LEVEL"}},
	}
	document["custom"] = map[string]any{
		"io.cnab.dependencies": map[string]any{"requires": map[string]any{"db": map[string]any{"bundle": "registry.example.com/shop/" + dependency}}},
		"io.cnab.parameter-sources": map[string]any{"db-url": map[string]any{
			"priority": []any{"dependencies.output"},
			"sources":  map[string]any{"dependencies.output": map[string]any{"dependency": "db", "name": "url"}},
		}},
	}
	return document
}

func (env *testEnv) parseStack(content string) engine.Stack {
	env.t.Helper()
	stackManifest, err := manifest.Decode([]byte(content), env.dir)
	if err != nil {
		env.t.Fatal(err)
	}
	return engine.Stack{Manifest: stackManifest}
}

func (env *testEnv) newEngine() *engine.Engine {
	env.t.Helper()
	nemoEngine, err := engine.New(append(env.engineOptions(), engine.WithHome(env.home))...)
	if err != nil {
		env.t.Fatal(err)
	}
	return nemoEngine
}

func (env *testEnv) newCLIOptions(stdout, stderr io.Writer, engineOptions []engine.Option) []command.CLIOption {
	return []command.CLIOption{
		command.WithInputStream(env.stdin),
		command.WithOutputStream(stdout),
		command.WithErrorStream(stderr),
		command.WithHome(env.home),
		command.WithVersion(nemoVersion),
		command.WithEngineOptions(engineOptions...),
	}
}

// executeNemo runs a command line in the process of the test and returns its
// exit code.
func (env *testEnv) executeNemo(ctx context.Context, stdout, stderr io.Writer, args []string, engineOptions []engine.Option) int {
	err := nemoMain(ctx, args, env.newCLIOptions(stdout, stderr, engineOptions)...)
	if err != nil {
		printCommandError(stderr, err)
		return 1
	}
	return 0
}

func (env *testEnv) runCommand(args ...string) commandResult {
	env.t.Helper()
	return env.runCommandContext(context.Background(), args...)
}

// runCommandContext runs one command line and adds its output to the
// transcripts.
func (env *testEnv) runCommandContext(ctx context.Context, args ...string) commandResult {
	env.t.Helper()
	var stdout, stderr bytes.Buffer
	exitCode := env.executeNemo(ctx, &stdout, &stderr, args, env.engineOptions())
	env.addTranscript(args, stdout.String(), stderr.String())
	return commandResult{
		stdout: stdout.String(),
		stderr: stderr.String(),
		failed: exitCode != 0,
	}
}

func (env *testEnv) addTranscript(args []string, stdout, stderr string) {
	var transcript strings.Builder
	transcript.WriteString("$ nemo " + strings.Join(args, " ") + "\n")
	for line := range strings.Lines(stderr) {
		transcript.WriteString("  2> " + line)
	}
	for line := range strings.Lines(stdout) {
		transcript.WriteString("  1> " + line)
	}
	text := strings.ReplaceAll(transcript.String(), env.dir, "$DIR")
	transcripts.Lock()
	defer transcripts.Unlock()
	transcripts.WriteString("### " + env.t.Name() + "\n" + text + "\n")
}

func (env *testEnv) mustRun(args ...string) commandResult {
	env.t.Helper()
	result := env.runCommand(args...)
	assertSucceeded(env.t, args, result)
	return result
}

func (env *testEnv) mustFail(expectedError string, args ...string) commandResult {
	env.t.Helper()
	result := env.runCommand(args...)
	assertFailed(env.t, args, result, expectedError)
	return result
}

// assertSucceeded and assertFailed take the t of a subtest.
func assertSucceeded(t *testing.T, args []string, result commandResult) {
	t.Helper()
	if result.failed {
		t.Fatalf("nemo %s: expected success, got %s", strings.Join(args, " "), result.stderr)
	}
}

func assertFailed(t *testing.T, args []string, result commandResult, expectedError string) {
	t.Helper()
	if !result.failed || !strings.Contains(result.stderr, expectedError) {
		t.Fatalf("nemo %s: expected a failure with %q, got failed %v and %s", strings.Join(args, " "), expectedError, result.failed, result.stderr)
	}
}

func assertContains(t *testing.T, text string, expected ...string) {
	t.Helper()
	for _, substring := range expected {
		if !strings.Contains(text, substring) {
			t.Errorf("expected %q in:\n%s", substring, text)
		}
	}
}

func assertNotContains(t *testing.T, text string, unexpected ...string) {
	t.Helper()
	for _, substring := range unexpected {
		if strings.Contains(text, substring) {
			t.Errorf("expected no %q in:\n%s", substring, text)
		}
	}
}

// modifyingActions returns the actions that the installers ran, in order,
// without the status ones.
func (env *testEnv) modifyingActions() []string {
	var actions []string
	for _, op := range env.driver.Operations() {
		if op.Action != "io.cnab.status" {
			actions = append(actions, op.Action+" "+op.Installation)
		}
	}
	return actions
}
