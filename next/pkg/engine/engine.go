// Package engine is nemo as a library. The CLI and the Terraform provider call it. The
// caller gives a stack, which has a manifest and maybe records. The engine plans the
// stack, applies the plan, uninstalls the stack and reads its status.
//
// The engine has nothing that belongs to one front end, such as flags, a terminal or exit
// codes. It reports its progress with events, and its failures with errors that have
// diagnostics.
package engine

import (
	"os"
	"os/user"
	"time"

	"github.com/cnabio/cnab-go/secrets"
	"github.com/google/go-containerregistry/pkg/authn"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/dockerhost"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/records"
)

// maxParallelOperations is how many installers and changes of the target run at once.
// Terraform runs as many operations at once by default.
const maxParallelOperations = 10

// Plugins has the parts that a front end builds an engine from: the drivers, the
// orchestrators and the records stores, by name, the readers of the bundles, of the values
// and of the logins, and the checks of gill. pkg/builtins has the plugins of nemo.
type Plugins struct {
	Drivers       driver.Factories
	Orchestrators orchestrator.Factories
	Records       records.StoreFactories
	// Bundles opens the source that bundles are read from.
	Bundles bundle.Factory
	// ValueStore reads the values that a manifest gives by their source, such as {env:
	// TOKEN}. It is the interface of cnab-go.
	ValueStore secrets.Store
	// ProjectValidators check what gill would deploy, before nemo changes anything. On an
	// orchestrator that has none, only gill checks it, when it installs.
	ProjectValidators installer.ProjectValidators
	// Keychain has the logins to the registries. If it is nil, they are those of docker
	// login, or of podman login.
	Keychain authn.Keychain
}

// Engine plans and runs stacks. The caller gives the stack at each call, because an
// Engine keeps none. Several calls may run at the same time.
type Engine struct {
	plugins      Plugins
	home         string
	events       event.Sink
	lockTimeout  time.Duration
	now          func() time.Time
	user         string
	version      string
	bundleSource bundle.Source
	renderer     load.Renderer
	newRunID     func() string
	// slots limits how many installers and changes of the target run at once, for
	// all the calls together.
	slots chan struct{}
}

// New returns an engine. WithPlugins is required.
func New(options ...Option) (*Engine, error) {
	currentUser, err := user.Current()
	if err != nil {
		currentUser = &user.User{Username: "unknown"}
	}
	hostName, err := os.Hostname()
	if err != nil {
		hostName = "unknown"
	}

	engine := &Engine{
		events:      event.Discard,
		lockTimeout: DefaultLockTimeout,
		now:         time.Now,
		user:        currentUser.Username + "@" + hostName,
		version:     "nemo dev",
		renderer:    load.ComposeRenderer{},
		newRunID:    cnab.NewRunID,
		slots:       make(chan struct{}, maxParallelOperations),
	}
	for _, applyOption := range options {
		if err := applyOption(engine); err != nil {
			return nil, err
		}
	}

	if len(engine.plugins.Drivers) == 0 || len(engine.plugins.Orchestrators) == 0 || engine.plugins.Bundles == nil || engine.plugins.ValueStore == nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "the engine requires drivers, orchestrators, a source of bundles and a store of values: pkg/builtins has those of nemo")
	}
	if engine.plugins.Keychain == nil {
		engine.plugins.Keychain = dockerhost.NewKeychain()
	}
	engine.bundleSource = engine.plugins.Bundles(engine.plugins.Keychain)
	return engine, nil
}

// newRecordsStore returns what reads and writes the records of a stack in this store.
func (e *Engine) newRecordsStore(openedStore records.Store, stackName string, events event.Sink) *store.StackRecordsStore {
	writer := e.user + ", " + e.version
	return store.NewStackRecordsStore(openedStore, stackName, writer, events)
}

// newBus returns the event bus of a call. It passes the events to the sink of the
// call, or to the sink of the engine if the call has none.
func (e *Engine) newBus(callEvents event.Sink, stackName, operation string) *bus.Bus {
	sink := callEvents
	if sink == nil {
		sink = e.events
	}
	return bus.New(sink, stackName, operation, e.now)
}
