package plan

import (
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// A person confirms a plan by its text alone.
func TestPlanString(t *testing.T) {
	formattedPlan := &Plan{
		Nodes: []Node{
			{
				ID:     "load:gill@sha256:1f",
				Kind:   KindImage,
				Name:   "gill@sha256:1f",
				Action: ActionLoad,
			},
			{
				ID:     "installation:api",
				Kind:   KindInstallation,
				Name:   "api",
				Action: ActionUninstall,
				Causes: []Cause{{Code: CauseRequested, Subject: "down"}},
			},
			{
				ID:     "image:shop/api@sha256:2e",
				Kind:   KindImage,
				Name:   "shop/api@sha256:" + strings.Repeat("2e", 32),
				Action: ActionRemove,
			},
			{
				ID:        "volume:shop_data",
				Kind:      KindVolume,
				Name:      "shop_data",
				Action:    ActionRemove,
				Causes:    []Cause{{Code: CauseRequested}},
				DependsOn: []string{"installation:api"},
			},
			{
				ID:        "network:shop_default",
				Kind:      KindNetwork,
				Name:      "shop_default",
				Action:    ActionRemove,
				Causes:    []Cause{{Code: CauseUnused}},
				DependsOn: []string{"installation:api"},
			},
		},
		Notes: errdefs.Diagnostics{{
			Severity: errdefs.SeverityInfo,
			Subject:  "installation:api",
			Summary:  "the last run ended while nemo was not running",
		}},
		Warnings: errdefs.Diagnostics{{
			Severity: errdefs.SeverityWarning,
			Summary:  "its images stay",
			Detail:   "nothing removes them",
		}},
	}

	text := formattedPlan.String()

	expectedText := `  1 image               load       the target does not have it
  api                   uninstall
  image shop/api        remove
  volume shop_data      remove     with its data
  network shop_default  remove     unused
note: installation api: the last run ended while nemo was not running
warning: its images stay
  nothing removes them
`
	if text != expectedText {
		t.Errorf("expected\n%s\ngot\n%s", expectedText, text)
	}
}

func TestNodeTitle(t *testing.T) {
	firstImage := Node{Kind: KindImage, Name: "shop/api@sha256:" + strings.Repeat("1f", 32)}
	secondImage := Node{Kind: KindImage, Name: "shop/api@sha256:" + strings.Repeat("2e", 32)}
	otherImage := Node{Kind: KindImage, Name: "shop/web@sha256:" + strings.Repeat("3d", 32)}
	titledPlan := &Plan{Nodes: []Node{firstImage, secondImage, otherImage}}

	tests := map[string]struct {
		node          Node
		expectedTitle string
	}{
		"installation":               {node: Node{Kind: KindInstallation, Name: "api"}, expectedTitle: "api"},
		"network":                    {node: Node{Kind: KindNetwork, Name: "shop_default"}, expectedTitle: "network shop_default"},
		"volume":                     {node: Node{Kind: KindVolume, Name: "shop_data"}, expectedTitle: "volume shop_data"},
		"image":                      {node: otherImage, expectedTitle: "image shop/web"},
		"image with a name of two":   {node: firstImage, expectedTitle: "image shop/api@sha256:1f1f1f1f1f1f"},
		"the other one of that name": {node: secondImage, expectedTitle: "image shop/api@sha256:2e2e2e2e2e2e"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			title := titledPlan.NodeTitle(test.node)
			if title != test.expectedTitle {
				t.Errorf("expected %q, got %q", test.expectedTitle, title)
			}
		})
	}
}
