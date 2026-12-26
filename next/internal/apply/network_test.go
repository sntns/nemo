package apply_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/target"
)

func TestApplyNetwork(t *testing.T) {
	ownService := target.Attachment{Stack: "shop", Installation: "api", Service: "api"}
	otherService := target.Attachment{Stack: "blog", Service: "blog_web"}
	tests := []struct {
		name   string
		action plan.Action
		// existingStack is the stack that has the network on the target, if any.
		existingStack string
		attachments   []target.Attachment
		// expectedError is empty if the node is done.
		expectedError string
		expectedCalls []string
	}{
		{
			name:          "create",
			action:        plan.ActionCreate,
			expectedCalls: []string{"create network/shop_default"},
		},
		{
			name:          "create one that exists since the plan",
			action:        plan.ActionCreate,
			existingStack: "blog",
			expectedError: "network shop_default: already exists",
		},
		{
			name:          "recreate under the services of the stack",
			action:        plan.ActionRecreate,
			existingStack: "shop",
			attachments:   []target.Attachment{ownService},
			expectedCalls: []string{"recreate network/shop_default"},
		},
		{
			name:          "recreate under the service of another stack",
			action:        plan.ActionRecreate,
			existingStack: "shop",
			attachments:   []target.Attachment{ownService, otherService},
			expectedError: "network shop_default has active endpoints (blog_web)",
		},
		{
			name:          "remove",
			action:        plan.ActionRemove,
			existingStack: "shop",
			expectedCalls: []string{"remove network/shop_default"},
		},
		{
			name:          "remove that of another stack",
			action:        plan.ActionRemove,
			existingStack: "blog",
			expectedError: "does not belong to stack shop",
		},
		{
			name:          "remove one in use",
			action:        plan.ActionRemove,
			existingStack: "shop",
			attachments:   []target.Attachment{ownService},
			expectedError: "has active endpoints (api)",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stack := newTestStack(t)
			if tc.existingStack != "" {
				stack.fakeTarget.AddNetwork(tc.existingStack, target.Network{Name: "shop_default", Hash: "sha256:old"})
			}
			stack.fakeTarget.AttachToNetwork("shop_default", tc.attachments...)
			result, err := stack.applier.Apply(t.Context(), newUpPlan(newNetworkNode(tc.action)), newBundlesWithNetwork(t), load.InstalledBundles{})
			if err != nil {
				t.Fatal(err)
			}

			nodeResult := result.Nodes[0]
			hasFailed := nodeResult.Status == event.Failed
			if hasFailed != (tc.expectedError != "") || !strings.Contains(nodeResult.Error, tc.expectedError) {
				t.Errorf("expected the error %q, got %+v", tc.expectedError, nodeResult)
			}
			if !slices.Equal(stack.fakeTarget.Calls(), tc.expectedCalls) {
				t.Errorf("expected the calls %v, got %v", tc.expectedCalls, stack.fakeTarget.Calls())
			}
		})
	}
}

// cancelingNetworkManager cancels the command while a network is recreated, and
// returns the error of the context that it was given.
type cancelingNetworkManager struct {
	orchestrator.NetworkManager
	cancel context.CancelFunc
}

func (m cancelingNetworkManager) RecreateNetwork(ctx context.Context, _ target.Network) error {
	m.cancel()
	return ctx.Err()
}

// Interrupted, it would leave services off the network.
func TestRecreateNetworkIsNotCanceled(t *testing.T) {
	stack := newTestStack(t)
	ctx, cancel := context.WithCancel(t.Context())
	stack.applier.NetworkManager = cancelingNetworkManager{
		NetworkManager: stack.applier.NetworkManager,
		cancel:         cancel,
	}
	result, err := stack.applier.Apply(ctx, newUpPlan(newNetworkNode(plan.ActionRecreate)), newBundlesWithNetwork(t), load.InstalledBundles{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Nodes[0].Status != event.Done {
		t.Errorf("expected the network recreated, got %+v", result.Nodes[0])
	}
}
