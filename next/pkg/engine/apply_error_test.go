package engine

import (
	"testing"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
)

func TestApplyErrorText(t *testing.T) {
	applyError := &ApplyError{Result: &Result{
		Plan: &plan.Plan{
			Stack: "shop",
			Nodes: []plan.Node{
				{
					ID:     "network:shop_default",
					Kind:   plan.KindNetwork,
					Name:   "shop_default",
					Action: plan.ActionCreate,
				},
				{
					ID:     "installation:api",
					Kind:   plan.KindInstallation,
					Name:   "api",
					Action: plan.ActionUpgrade,
				},
				{
					ID:     "installation:web",
					Kind:   plan.KindInstallation,
					Name:   "web",
					Action: plan.ActionInstall,
				},
				{
					ID:     "installation:job",
					Kind:   plan.KindInstallation,
					Name:   "job",
					Action: plan.ActionInstall,
				},
				{
					ID:     "installation:db",
					Kind:   plan.KindInstallation,
					Name:   "db",
					Action: plan.ActionInstall,
				},
			},
		},
		Nodes: []plan.NodeResult{
			{
				ID:     "network:shop_default",
				Status: event.Failed,
				Error:  "shop_default: pool overlaps:",
			},
			{
				ID:     "installation:api",
				Status: event.Failed,
				Error:  "exited with 1",
				Reason: "no such\n  table",
			},
			{
				ID:     "installation:web",
				Status: event.Canceled,
			},
			{
				ID:        "installation:job",
				Status:    event.NotRun,
				BlockedBy: "installation:api",
			},
			{
				ID:     "installation:db",
				Status: event.Done,
			},
		},
	}}

	expected := "shop: network shop_default: pool overlaps; api: upgrade failed: no such table; canceled: web; not run: job"
	if got := applyError.Error(); got != expected {
		t.Errorf("expected %q, got %q", expected, got)
	}
}
