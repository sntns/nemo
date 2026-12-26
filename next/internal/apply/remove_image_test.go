package apply_test

import (
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/target"
)

func TestRemoveImage(t *testing.T) {
	tests := []struct {
		name                 string
		attachments          []target.Attachment
		expectedStatus       event.Status
		expectedRemovedCount int
	}{
		{
			name:                 "unused",
			expectedStatus:       event.Done,
			expectedRemovedCount: 1,
		},
		{
			name:                 "in use",
			attachments:          []target.Attachment{{Stack: "blog", Service: "blog_web"}},
			expectedStatus:       event.Unchanged,
			expectedRemovedCount: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stack := newTestStack(t)
			stack.fakeTarget.AttachToImage("proxy:1", tc.attachments...)
			removeNode := plan.Node{
				ID:     "image:proxy:1",
				Kind:   plan.KindImage,
				Name:   "proxy:1",
				Action: plan.ActionRemove,
			}
			result, err := stack.applier.Apply(t.Context(), newUpPlan(removeNode), newBundlesWithNetwork(t), load.InstalledBundles{})
			if err != nil {
				t.Fatal(err)
			}
			if result.Nodes[0].Status != tc.expectedStatus {
				t.Errorf("expected the status %s, got %+v", tc.expectedStatus, result.Nodes[0])
			}
			if got := len(stack.fakeTarget.RemovedImages()); got != tc.expectedRemovedCount {
				t.Errorf("expected %d images removed, got %v", tc.expectedRemovedCount, stack.fakeTarget.Calls())
			}
		})
	}
}
