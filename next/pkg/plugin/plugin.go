// Package plugin opens the drivers and the orchestrators by the names that a
// manifest gives them. Both are opened with a Config. The records backends are
// opened in package records, which only uses Find.
package plugin

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/cnabio/cnab-go/secrets"
	"github.com/google/go-containerregistry/pkg/authn"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/target"
)

// Config has what a driver or an orchestrator is opened with. The plugin keeps
// what it needs, because its methods do not receive it again.
type Config struct {
	// Stack is the name of the stack. An orchestrator only works on this stack.
	Stack string
	// Endpoint is the address of the Docker of the target. A plugin that uses no
	// Docker ignores it.
	Endpoint target.Endpoint
	// Settings is the block of the manifest that belongs to the plugin.
	Settings Settings
	// ValueStore reads the value of a source of the settings, such as {env: NAME}
	// or {path: FILE}. The plugin decodes a source into a valuesource.Source of
	// cnab-go.
	ValueStore secrets.Store
	// Keychain has the logins to the registries, for a plugin that pulls images.
	Keychain authn.Keychain
	// GetGillImage returns an image that contains gill, the installer program of
	// nemo. An orchestrator runs it on the nodes that nemo cannot reach. It is the
	// image of an installer of the stack, or an empty string if the records have no
	// bundle that nemo built. It is a function because nemo opens the plugin before
	// it reads the records.
	GetGillImage func() string
	// Events receives the progress of the plugin, for example that it pulls an
	// image or waits for a node. It is never nil.
	Events event.Sink
}

// Settings is the block of the manifest that belongs to a plugin:
// installer.<driver> or target.<orchestrator>.
type Settings struct {
	// Place is the place of the block in the manifest, for the errors, such as
	// installer.kubernetes.
	Place string
	// JSON is empty when the manifest has no such block.
	JSON json.RawMessage
}

// Decode reads the block into a struct, by its json tags. It returns an error
// for a key that the struct does not have. A field without omitempty is
// required: Decode returns an error if its key is missing, null or an empty
// text. The error lists all the mistakes with their places.
func (s Settings) Decode(destination any) error {
	remainingValues := map[string]json.RawMessage{}
	if len(s.JSON) > 0 {
		if err := json.Unmarshal(s.JSON, &remainingValues); err != nil {
			return newDecodeError(s.Place, err, reflect.TypeOf(remainingValues))
		}
	}

	var diagnostics errdefs.Diagnostics
	settings := reflect.ValueOf(destination).Elem()
	for _, field := range reflect.VisibleFields(settings.Type()) {
		key, options, _ := strings.Cut(field.Tag.Get("json"), ",")
		if key == "" || key == "-" {
			// An embedded struct has no key. VisibleFields also returns its
			// fields.
			continue
		}

		fieldValue := settings.FieldByIndex(field.Index)
		rawValue, isGiven := remainingValues[key]
		delete(remainingValues, key)
		if isGiven {
			decoder := json.NewDecoder(bytes.NewReader(rawValue))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(fieldValue.Addr().Interface()); err != nil {
				diagnostics = append(diagnostics, newDecodeError(s.Place+"."+key, err, fieldValue.Type())...)
				continue
			}
		}

		isRequired := !strings.Contains(options, "omitempty")
		isEmptyText := fieldValue.Kind() == reflect.String && fieldValue.IsZero()
		if isRequired && (!isGiven || string(rawValue) == "null" || isEmptyText) {
			diagnostics = append(diagnostics, errdefs.NewInvalidFieldError(s.Place+"."+key, "this setting is required")...)
		}
	}
	for _, unknownKey := range slices.Sorted(maps.Keys(remainingValues)) {
		diagnostics = append(diagnostics, errdefs.NewInvalidFieldError(s.Place+"."+unknownKey, "unknown key")...)
	}
	return diagnostics.Err()
}

// Factories has the drivers or the orchestrators that nemo knows, by the name
// that a manifest uses. A factory reads its Config and does not connect to
// anything: the plugin connects at its first call that has a context. The error
// of a factory names a place of the manifest, as Settings.Decode and
// errdefs.NewInvalidFieldError do.
type Factories[P any] map[string]func(Config) (P, error)

// Open opens a plugin. kind is the kind of plugin, for the errors.
func (f Factories[P]) Open(kind, name string, config Config) (P, error) {
	openPlugin, err := Find(kind, f, name)
	if err != nil {
		var noPlugin P
		return noPlugin, err
	}
	return openPlugin(config)
}

// Find looks up a name in a table. If the name is not there, the error lists
// the known names.
func Find[T any](kind string, table map[string]T, name string) (T, error) {
	plugin, ok := table[name]
	if !ok {
		knownNames := slices.Sorted(maps.Keys(table))
		return plugin, errdefs.Errorf(errdefs.ErrUnsupported, "unknown %s %s: this version of nemo has %s", kind, name, strings.Join(knownNames, ", "))
	}
	return plugin, nil
}
