package manifest_test

import (
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/manifest"
)

func TestCheckDocumentSources(t *testing.T) {
	const noSourceKey = "expected a source: env, path, command or value"
	const noSource = "expected a source: {env: NAME}, {path: FILE}, {command: COMMAND} or {value: VALUE}"
	const emptyTLS = "target.tls: set ca, or cert and key, or remove tls"
	tests := []struct {
		name     string
		text     string
		expected string
	}{
		{
			name:     "credential with two sources",
			text:     "target: {orchestrator: swarm}\ncredentials: [{name: a, source: {env: A, path: b}}]",
			expected: "multiple key/value pairs specified for source but only one may be defined",
		},
		{
			name:     "credential without a source",
			text:     "target: {orchestrator: swarm}\ncredentials: [{name: a}]",
			expected: "credentials.a: " + noSourceKey,
		},
		{
			name:     "credential with a text for a source",
			text:     "target: {orchestrator: swarm}\ncredentials: [{name: a, source: A}]",
			expected: "credentials.a.source: " + noSource,
		},
		{
			name:     "credential with nothing after source",
			text:     "target: {orchestrator: swarm}\ncredentials: [{name: a, source: }]",
			expected: "credentials.a.source: " + noSource,
		},
		{
			name:     "misspelt key of tls",
			text:     `target: {orchestrator: swarm, host: "tcp://h", tls: {caa: {env: C}}}`,
			expected: "target.tls.caa: unknown key. Did you mean ca?",
		},
		{
			name:     "empty source of tls",
			text:     `target: {orchestrator: swarm, host: "tcp://h", tls: {ca: {}}}`,
			expected: "target.tls.ca: expected a source: env, path",
		},
		{
			name:     "nothing after a source of tls",
			text:     `target: {orchestrator: swarm, host: "tcp://h", tls: {ca: }}`,
			expected: "target.tls.ca: expected a source: {env: NAME}",
		},
		{
			name:     "empty tls",
			text:     `target: {orchestrator: swarm, host: "tcp://h", tls: {}}`,
			expected: emptyTLS,
		},
		{
			name:     "nothing after tls",
			text:     `target: {orchestrator: swarm, host: "tcp://h", tls: }`,
			expected: emptyTLS,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeAndValidate("schemaVersion: 1\nname: shop\n" + tc.text + "\n")
			if err == nil || !strings.Contains(err.Error(), tc.expected) {
				t.Errorf("expected %q in the error, got %v", tc.expected, err)
			}
		})
	}
}

// A line of the error starts with the place of a mistake, and says what to
// write.
func TestCheckDocumentPlaces(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		expected string
	}{
		{
			name:     "list for a version, in an installation without a name",
			text:     "installations: [{bundle: {version: [1.40]}}]",
			expected: "installations[0].bundle.version: expected a string",
		},
		{
			name:     "text for keys",
			text:     "installations: [{name: api, bundle: 1.4.0}]",
			expected: "api: bundle: expected a mapping with these keys: digest, file, repository, version",
		},
		{
			name:     "keys for a list",
			text:     "installations: {api: {}}",
			expected: "installations: expected a list",
		},
		{
			name:     "text for a whole number",
			text:     "history: ten\ninstallations: []",
			expected: "history: expected a whole number",
		},
		{
			name:     "text for a boolean",
			text:     "networks: {edge: {external: yes please}}\ninstallations: []",
			expected: "networks.edge.external: expected true or false",
		},
		{
			name:     "misspelt key of the second installation",
			text:     "installations: [{name: web, bundle: {version: 1.0.0}}, {name: api, bundle: {version: 1.4.0}, paramters: {level: debug}}]",
			expected: "api: paramters: unknown key. Did you mean parameters?",
		},
		{
			name:     "list for a parameter",
			text:     "installations: [{name: web, bundle: {version: 1.0.0}}, {name: api, bundle: {version: 1.4.0}, parameters: {level: [debug]}}]",
			expected: "api: parameters.level: expected a string, a number, a boolean or a source",
		},
		{
			name:     "two sources for a parameter",
			text:     "installations: [{name: web, bundle: {version: 1.0.0}}, {name: api, bundle: {version: 1.4.0}, parameters: {level: {env: A, path: b}}}]",
			expected: "api: parameters.level: multiple key/value pairs specified for source but only one may be defined",
		},
		{
			name:     "list for the source of a parameter",
			text:     "installations: [{name: web, bundle: {version: 1.0.0}}, {name: api, bundle: {version: 1.4.0}, parameters: {level: {env: [A]}}}]",
			expected: "api: parameters.level.env: expected a string",
		},
		{
			name:     "misspelt key in a merged anchor",
			text:     "x: &a {bundle: {verson: 1.0.0}}\ninstallations: [{name: api, <<: *a}]",
			expected: "api: bundle.verson: unknown key. Did you mean version?",
		},
		{
			name:     "misspelt key in one of several merged anchors",
			text:     "y: &a {sensitve: []}\nx: &b {}\ninstallations: [{name: api, <<: [*a, *b]}]",
			expected: "api: sensitve: unknown key. Did you mean sensitive?",
		},
		{
			name:     "misspelt key of the target",
			text:     "target: {orchestrator: swarm, hots: tcp://h}\ninstallations: []",
			expected: "target.hots: unknown key. Did you mean host?",
		},
		{
			name:     "configuration of nemo 0.21",
			text:     "target: {orchestrator: swarm, configuration: {images: load}}\ninstallations: []",
			expected: "target.configuration: unknown key: move the keys of this block under target",
		},
		{
			name:     "number that JSON does not have, for a whole number",
			text:     "history: 0x10\ninstallations: []",
			expected: "history: expected a whole number",
		},
		{
			name:     "text for the installer",
			text:     "installer: kubernetes\ninstallations: []",
			expected: "installer: expected a mapping with these keys: deadline, driver",
		},
		{
			name:     "deadline that is not a duration",
			text:     "installer: {deadline: an hour}\ninstallations: []",
			expected: "installer.deadline: expected a duration such as 30m or 1h",
		},
		{
			name:     "number for a deadline",
			text:     "installer: {deadline: 30}\ninstallations: []",
			expected: "installer.deadline: expected a duration such as 30m or 1h",
		},
		{
			name:     "misspelt key of the installer",
			text:     "installer: {deadlin: 30m}\ninstallations: []",
			expected: "installer.deadlin: unknown key. Did you mean deadline?",
		},
		{
			name:     "settings of an orchestrator that is not set",
			text:     "target: {swarm: {}}\ninstallations: []",
			expected: "target.swarm: unknown key: if these are the settings of an orchestrator, also set target.orchestrator",
		},
		{
			name:     "remote with an unknown variable",
			text:     "remote: docker://shop/{{ .Component }}:{{ .Tag }}\ninstallations: [{name: api, bundle: {version: 1.4.0}}]",
			expected: "remote: unknown variable {{.Tag}}: use {{.Component}} and {{.Version}}",
		},
		{
			name:     "word alone for the records",
			text:     "records: target\ninstallations: []",
			expected: "records: the location target no longer exists: give a folder, such as ./records, or a shared location, such as s3://BUCKET/PREFIX",
		},
		{
			name:     "home of nemo 0.21 for the records",
			text:     "records: home\ninstallations: []",
			expected: "records: remove this line: without it, the records are in the home of nemo, ~/.nemo by default",
		},
		{
			name:     "folder without a dot for the records",
			text:     "records: state/shop\ninstallations: []",
			expected: "records: state/shop is not a valid location: for a folder, write ./state/shop",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeAndValidate("schemaVersion: 1\nname: shop\n" + tc.text + "\n")
			if err == nil || !strings.Contains("\n"+err.Error()+"\n", "\n"+tc.expected) {
				t.Fatalf("expected a line that starts with %q, got %v", tc.expected, err)
			}
			if strings.Contains(err.Error(), "json") || strings.Contains(err.Error(), "invalid argument") {
				t.Errorf("expected no words of the code, got %v", err)
			}
		})
	}
}

// Nothing after a key is the same as no key.
func TestCheckDocumentEmptyValues(t *testing.T) {
	stackManifest, err := decodeAndValidate("schemaVersion: 1\nname: shop\nhistory:\ninstaller: {driver: , deadline: }\ntarget:\ninstallations: [{name: api, bundle: {version: 1.4.0, repository: shop/api}, parameters: }]\n")
	if err != nil {
		t.Fatal(err)
	}
	if stackManifest.Installer.EffectiveDeadline() != manifest.DefaultDeadline {
		t.Errorf("expected the default deadline, got %s", stackManifest.Installer.Deadline)
	}
}

func TestCheckDocumentReportsEveryMistake(t *testing.T) {
	_, err := decodeAndValidate(`
schemaVersion: 1
name: shop
target: {hots: a}
installations:
  - {name: api, bundle: {version: [1.4]}, override: {file: 5}}
  - {name: web, bundel: {}}
`)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, expected := range []string{"api: bundle.version", "\nweb: bundel"} {
		if !strings.Contains(err.Error(), expected) {
			t.Errorf("expected %q in the error, got %v", expected, err)
		}
	}
}
