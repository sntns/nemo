package plan

import (
	"strings"
	"testing"
)

// The text says what a person has to know. The JSON has every cause.
func TestDescribeAction(t *testing.T) {
	bundleChanged := Cause{Code: CauseBundleChanged, From: "1.4.0", To: "1.5.0"}
	knownAfterApply := Cause{Code: CauseKnownAfterApply, Subject: "db-url"}
	tests := map[string]struct {
		causes              []Cause
		expectedDescription string
	}{
		"nothing changed": {
			causes: []Cause{{Code: CauseConverge}, knownAfterApply},
		},
		"new installation": {
			causes: []Cause{{Code: CauseNew}, knownAfterApply},
		},
		"bundle changed": {
			causes:              []Cause{bundleChanged, knownAfterApply},
			expectedDescription: "bundle 1.4.0 → 1.5.0",
		},
		"parameter known after apply alone": {
			causes:              []Cause{knownAfterApply},
			expectedDescription: "parameter db-url known after apply",
		},
		"parameter changed": {
			causes:              []Cause{{Code: CauseParameterChanged, Subject: "log-level", From: "info", To: "debug"}},
			expectedDescription: "parameter log-level: info → debug",
		},
		"parameter given for the first time": {
			causes:              []Cause{{Code: CauseParameterChanged, Subject: "log-level", To: "debug"}},
			expectedDescription: "parameter log-level: none → debug",
		},
		"secret parameter changed": {
			causes:              []Cause{{Code: CauseParameterChanged, Subject: "key"}},
			expectedDescription: "parameter key changed",
		},
		"long value": {
			causes:              []Cause{{Code: CauseParameterChanged, Subject: "rules", From: strings.Repeat("a", 41), To: "b"}},
			expectedDescription: "parameter rules changed",
		},
		"value on two lines": {
			causes:              []Cause{{Code: CauseParameterChanged, Subject: "rules", From: "a\nb", To: "b"}},
			expectedDescription: "parameter rules changed",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			node := Node{Kind: KindInstallation, Causes: test.causes}
			description := node.DescribeAction()
			if description != test.expectedDescription {
				t.Errorf("expected %q, got %q", test.expectedDescription, description)
			}
		})
	}
}
