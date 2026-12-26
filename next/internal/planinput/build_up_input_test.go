package planinput_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/target"
)

func TestBuildUpInputProblems(t *testing.T) {
	tests := map[string]struct {
		changeStack     func(stack *testStack)
		expectedProblem string
	}{
		"none": {},
		"dependency that no installation gives": {
			changeStack: func(stack *testStack) {
				stack.manifestBundles.Problems = errdefs.Diagnostics{
					errdefs.NewErrorDiagnostic("api", errdefs.ErrInvalid, "requires db, bound to none"),
				}
			},
			expectedProblem: "requires db, bound to none",
		},
		"input that cannot be read": {
			changeStack: func(stack *testStack) {
				stack.sourceError = errors.New("vault is sealed")
			},
			expectedProblem: "vault is sealed",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			stack := newTestStack(t)
			if test.changeStack != nil {
				test.changeStack(stack)
			}

			input := stack.buildUpInput(t)

			checkProblem(t, input.Problems, test.expectedProblem)
		})
	}
}

// checkProblem checks that the expected problem is the only one, or that there is none.
func checkProblem(t *testing.T, problems errdefs.Diagnostics, expectedProblem string) {
	t.Helper()
	if expectedProblem == "" {
		if len(problems) > 0 {
			t.Errorf("expected no problem, got %v", problems)
		}
		return
	}
	if len(problems) != 1 || !strings.Contains(problems[0].Error(), expectedProblem) {
		t.Errorf("expected problem %q, got %v", expectedProblem, problems)
	}
}

// The networks and the volumes are inspected in one step: a person sees one line.
func TestBuildUpInputEvents(t *testing.T) {
	stack := newTestStack(t)
	recorder := &event.Recorder{}
	stack.builder.Events = recorder

	stack.buildUpInput(t)

	var statuses []event.Status
	for _, emittedEvent := range recorder.Events() {
		if emittedEvent.Action == event.ActionObserve {
			statuses = append(statuses, emittedEvent.Status)
		}
	}
	expectedStatuses := []event.Status{event.Working, event.Done}
	if !slices.Equal(statuses, expectedStatuses) {
		t.Errorf("expected one step %v, got %v", expectedStatuses, statuses)
	}
}

func TestBuildUpInputDesiredInstallation(t *testing.T) {
	stack := newTestStack(t)

	api := stack.buildUpInput(t).Desired[1]

	if !api.IsDockerRequired {
		t.Error("expected api to need a Docker")
	}
	if len(api.MissingCredentials) > 0 {
		t.Errorf("expected no missing credential, got %v", api.MissingCredentials)
	}
	if !slices.Equal(api.UnknownParameters, []string{"db-url"}) {
		t.Errorf("expected db-url to be unknown, got %v", api.UnknownParameters)
	}
	if api.OutputSources["state"] != "state" {
		t.Errorf("expected the output state to be the value of the parameter state, got %v", api.OutputSources)
	}
}

func TestBuildUpInputMissingCredential(t *testing.T) {
	stack := newTestStack(t)
	stack.removeAPIInputs()

	api := stack.buildUpInput(t).Desired[1]

	if !slices.Equal(api.MissingCredentials, []string{"token"}) {
		t.Errorf("expected token to be missing, got %v", api.MissingCredentials)
	}
}

func TestBuildUpInputNetworkUsers(t *testing.T) {
	tests := map[string]struct {
		attachment         target.Attachment
		expectedUsedBy     []string
		expectedOtherUsers []string
	}{
		"service of the stack": {
			attachment: target.Attachment{
				Stack:        "shop",
				Installation: "api",
				Service:      "shop_api",
			},
			expectedUsedBy: []string{"api"},
		},
		"service of another stack": {
			attachment: target.Attachment{
				Stack:        "blog",
				Installation: "web",
				Service:      "blog_web",
			},
			expectedOtherUsers: []string{"blog_web of stack blog"},
		},
		"container that nemo did not make": {
			attachment:         target.Attachment{Service: "debug-shell"},
			expectedOtherUsers: []string{"debug-shell"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			stack := newTestStack(t)
			networkID := stack.addNetwork(t, stackNetwork)
			stack.target.AttachToNetwork("shop_default", test.attachment)

			input := stack.buildUpInput(t, "api")

			if len(input.Networks) != 1 {
				t.Fatalf("expected one network, got %+v", input.Networks)
			}
			network := input.Networks[0]
			if network.Inspection.ID != networkID {
				t.Errorf("expected network %s, got %s", networkID, network.Inspection.ID)
			}
			if !slices.Equal(network.DeclaredBy, []string{"api"}) {
				t.Errorf("expected the network to be declared by api, got %v", network.DeclaredBy)
			}
			if !slices.Equal(network.UsedBy, test.expectedUsedBy) {
				t.Errorf("expected installations %v on the network, got %v", test.expectedUsedBy, network.UsedBy)
			}
			if !slices.Equal(network.OtherUsers, test.expectedOtherUsers) {
				t.Errorf("expected other users %v, got %v", test.expectedOtherUsers, network.OtherUsers)
			}
			if input.Desired[1].ObjectIDs[networkNodeID] != networkID {
				t.Errorf("expected api on network %s, got %v", networkID, input.Desired[1].ObjectIDs)
			}
		})
	}
}

func TestBuildUpInputUnsupportedNetwork(t *testing.T) {
	stack := newTestStack(t)
	unsupportedError := errors.New("no such driver option")
	stack.target.RefuseNetwork("shop_default", unsupportedError)

	inspection := stack.buildUpInput(t).Networks[0].Inspection

	if !errors.Is(inspection.UnsupportedError, unsupportedError) {
		t.Errorf("expected error %v, got %v", unsupportedError, inspection.UnsupportedError)
	}
	if inspection.Exists {
		t.Error("expected the network not to exist")
	}
}

// The declaration of the network changed. The network stays if the command does not name
// every installation on it, and api is on the one that is there.
func TestBuildUpInputChangedNetwork(t *testing.T) {
	tests := map[string]struct {
		usedBy                []string
		installations         []string
		expectedUsedByIgnored []string
		isKept                bool
	}{
		"web is on it and not named": {
			usedBy:                []string{"api", "web"},
			installations:         []string{"api"},
			expectedUsedByIgnored: []string{"web"},
			isKept:                true,
		},
		"api is alone on it": {
			usedBy:        []string{"api"},
			installations: []string{"api"},
		},
		"whole stack": {
			usedBy: []string{"api", "web"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			stack := newTestStack(t)
			formerNetwork := stackNetwork
			formerNetwork.Hash = "sha256:before"
			networkID := stack.addNetwork(t, formerNetwork)
			for _, installationName := range test.usedBy {
				stack.target.AttachToNetwork("shop_default", target.Attachment{
					Stack:        "shop",
					Installation: installationName,
					Service:      installationName,
				})
			}

			input := stack.buildUpInput(t, test.installations...)

			network := input.Networks[0]
			if planner.MustKeepNetwork(network) != test.isKept {
				t.Errorf("expected the network to be kept: %t, got %+v", test.isKept, network)
			}
			if !slices.Equal(network.UsedByIgnored, test.expectedUsedByIgnored) {
				t.Errorf("expected ignored installations %v, got %v", test.expectedUsedByIgnored, network.UsedByIgnored)
			}
			isAPIOnFormerNetwork := input.Desired[1].ObjectIDs[networkNodeID] == networkID
			if isAPIOnFormerNetwork != test.isKept {
				t.Errorf("expected api on the former network %t, got %v", test.isKept, input.Desired[1].ObjectIDs)
			}
		})
	}
}
