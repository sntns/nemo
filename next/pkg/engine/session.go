package engine

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/cnabio/cnab-go/secrets"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// stackSession is one command on one stack, with the plugins that its manifest names.
// openSession does not connect to the target. connectTarget does.
type stackSession struct {
	engine       *Engine
	manifest     *manifest.Manifest
	callerInputs manifest.CallerInputs
	recordsInfo  RecordsInfo
	recordsStore *store.Store
	events       *bus.Bus
	valueStore   secrets.Store
	// orchestrator is nil for a stack that names none.
	orchestrator orchestrator.Orchestrator
	// driver is nil until openDriver, for a command that may run no installer.
	driver driver.Driver
	// gillImage is the image of gill, the installer program of nemo, from the records. The
	// orchestrator reads it with GetGillImage, when it runs gill on a node. It is empty until
	// the command sets it, or if the records have none.
	gillImage string
	// endCommandStep emits the end of the step of the command.
	endCommandStep func(error)
}

// openSession opens a command on a stack, and emits the start of its step. The
// caller defers close, unless openSession returned an error.
func (e *Engine) openSession(stack Stack, operation string, callEvents event.Sink, callerInputs manifest.CallerInputs) (*stackSession, error) {
	stackName := stack.name()
	if stack.Manifest == nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%s: %s requires the manifest of the stack, because the records do not contain the address of the target", stackName, operation)
	}
	if err := stack.Manifest.Validate(); err != nil {
		return nil, err
	}
	recordsBackend, recordsInfo, err := e.openRecords(stack)
	if err != nil {
		return nil, err
	}

	events := e.newBus(callEvents, stackName, operation)
	recordsStore := e.newRecordsStore(recordsBackend, stackName, events)
	recordsStore.SavedByCaller = stack.RecordsBackend != nil
	session := &stackSession{
		engine:         e,
		manifest:       stack.Manifest,
		callerInputs:   callerInputs,
		recordsInfo:    recordsInfo,
		recordsStore:   recordsStore,
		events:         events,
		valueStore:     inputs.NewCachedStore(e.plugins.ValueStore),
		endCommandStep: event.StartStep(events, event.Event{Action: event.Action(operation)}),
	}

	orchestratorName := stack.Manifest.Target.Orchestrator
	if orchestratorName == "" {
		return session, nil
	}
	pluginConfig, err := session.newPluginConfig("target."+orchestratorName, stack.Manifest.Target.Settings[orchestratorName])
	if err != nil {
		session.close(err)
		return nil, err
	}
	openedOrchestrator, err := e.plugins.Orchestrators.Open("orchestrator", orchestratorName, pluginConfig)
	if err != nil {
		session.close(err)
		return nil, err
	}
	session.orchestrator = openedOrchestrator
	return session, nil
}

// close closes the connections and emits how the command ended. A connection that
// does not close is a warning: what the command did is done.
func (s *stackSession) close(commandError error) {
	var closeErrors []error
	if s.driver != nil {
		closeErrors = append(closeErrors, s.driver.Close())
	}
	if s.orchestrator != nil {
		closeErrors = append(closeErrors, s.orchestrator.Close())
	}
	if err := errors.Join(closeErrors...); err != nil {
		s.events.Emit(event.Event{
			Kind: event.Warning,
			Text: "could not close the connections: " + err.Error(),
		})
	}
	s.endCommandStep(commandError)
}

// openDriver opens the driver that runs the installers.
func (s *stackSession) openDriver() error {
	driverName := s.manifest.Installer.DriverName()
	pluginConfig, err := s.newPluginConfig("installer."+driverName, s.manifest.Installer.Settings[driverName])
	if err != nil {
		return err
	}
	openedDriver, err := s.engine.plugins.Drivers.Open("driver", driverName, pluginConfig)
	if err != nil {
		return err
	}
	s.driver = openedDriver
	return nil
}

// newPluginConfig returns what a driver or an orchestrator is opened with.
// settingsPlace is where its settings are in the manifest.
func (s *stackSession) newPluginConfig(settingsPlace string, settings json.RawMessage) (plugin.Config, error) {
	manifestTarget := s.manifest.Target
	endpoint := target.Endpoint{
		Host:    manifestTarget.Host,
		Context: manifestTarget.Context,
		Socket:  manifestTarget.Socket,
	}
	if manifestTarget.TLS != nil {
		ca, err := s.readTLSValue("target.tls.ca", manifestTarget.TLS.CA)
		if err != nil {
			return plugin.Config{}, err
		}
		cert, err := s.readTLSValue("target.tls.cert", manifestTarget.TLS.Cert)
		if err != nil {
			return plugin.Config{}, err
		}
		key, err := s.readTLSValue("target.tls.key", manifestTarget.TLS.Key)
		if err != nil {
			return plugin.Config{}, err
		}
		endpoint.CA = ca
		endpoint.Cert = cert
		endpoint.Key = key
	}

	return plugin.Config{
		Stack:    s.manifest.Name,
		Endpoint: endpoint,
		Settings: plugin.Settings{
			Place: settingsPlace,
			JSON:  settings,
		},
		ValueStore:   s.valueStore,
		Keychain:     s.engine.plugins.Keychain,
		GetGillImage: func() string { return s.gillImage },
		Events:       s.events,
	}, nil
}

// readTLSValue reads a certificate or a key of the TLS, or nil if the manifest does not
// give it. An empty one is refused: the host would be connected to without it.
func (s *stackSession) readTLSValue(manifestPlace string, source *manifest.Source) ([]byte, error) {
	if source == nil {
		return nil, nil
	}
	value, err := s.valueStore.Resolve(source.Key, source.Value)
	if err != nil {
		return nil, errdefs.NewInvalidFieldError(manifestPlace, "%v", err)
	}
	if strings.TrimSpace(value) == "" {
		return nil, errdefs.NewInvalidFieldError(manifestPlace, "value is empty")
	}
	return []byte(value), nil
}

// getMaxRuns is how many finished runs the records keep for each installation.
func (s *stackSession) getMaxRuns() int {
	if s.manifest.History == 0 {
		return manifest.DefaultHistory
	}
	return s.manifest.History
}
