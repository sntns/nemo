package compose

import (
	"cmp"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"

	"github.com/sntns/nemo/next/pkg/event"
)

func TestRemoveNetwork(t *testing.T) {
	testCases := map[string]struct {
		networkUses         int
		containers          []container.Summary
		listContainersError error
		timeout             time.Duration
		expectedStatus      event.Status
		expectedText        string
		expectedRemovals    int
	}{
		"a network that nothing uses": {
			networkUses:      0,
			expectedStatus:   event.Done,
			expectedText:     "removed",
			expectedRemovals: 1,
		},
		"a network that Docker releases later": {
			networkUses:      2,
			expectedStatus:   event.Done,
			expectedText:     "removed",
			expectedRemovals: 3,
		},
		"a network that a container is on": {
			networkUses:      2,
			containers:       []container.Summary{{ID: "0000000000000000000000000000old0"}},
			expectedStatus:   event.Unchanged,
			expectedText:     "kept, still in use",
			expectedRemovals: 1,
		},
		"a network that Docker never releases": {
			networkUses:      100,
			expectedStatus:   event.Unchanged,
			expectedText:     "kept, still in use",
			expectedRemovals: 32,
		},
		"a network whose containers cannot be listed": {
			networkUses:         2,
			listContainersError: errors.New("connection reset by peer"),
			expectedStatus:      event.Unchanged,
			expectedText:        "kept: nemo could not check whether the network is still in use",
			expectedRemovals:    1,
		},
		"a network that Docker had not released when the time ran out": {
			networkUses:      100,
			timeout:          1500 * time.Millisecond,
			expectedStatus:   event.Unchanged,
			expectedText:     "kept: nemo could not check whether the network is still in use",
			expectedRemovals: 2,
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dockerEngine := &fakeDocker{
					networkUses:         testCase.networkUses,
					containers:          testCase.containers,
					listContainersError: testCase.listContainersError,
				}
				var events event.Recorder
				deployer := newDeployer(dockerEngine, &events)
				existingNetwork := network.Summary{Network: network.Network{ID: "4f2a", Name: "shop_default"}}

				ctx, cancel := context.WithTimeout(t.Context(), cmp.Or(testCase.timeout, time.Hour))
				defer cancel()

				if err := deployer.removeNetwork(ctx, existingNetwork); err != nil {
					t.Fatal(err)
				}

				if removals := dockerEngine.count("remove network"); removals != testCase.expectedRemovals {
					t.Errorf("expected %d removals, got %d", testCase.expectedRemovals, removals)
				}
				emitted := events.Events()
				if len(emitted) != 1 {
					t.Fatalf("expected 1 event, got %+v", emitted)
				}
				if emitted[0].Resource != "network:shop_default" {
					t.Errorf("expected the event of network:shop_default, got %s", emitted[0].Resource)
				}
				if emitted[0].Status != testCase.expectedStatus || emitted[0].Text != testCase.expectedText {
					t.Errorf("expected %s %q, got %s %q", testCase.expectedStatus, testCase.expectedText, emitted[0].Status, emitted[0].Text)
				}
			})
		})
	}
}
