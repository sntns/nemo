// Package plantest writes a plan as the tests compare it.
package plantest

import (
	"strings"

	"github.com/sntns/nemo/next/pkg/plan"
)

// FormatNodes returns a line for each node, with everything that it says: what it
// does, every cause, and what it waits for.
func FormatNodes(formattedPlan *plan.Plan) []string {
	var lines []string
	for _, node := range formattedPlan.Nodes {
		var causes []string
		for _, cause := range node.Causes {
			causes = append(causes, cause.String())
		}
		line := strings.TrimSpace(node.ID + " " + string(node.Action) + " " + strings.Join(causes, "; "))
		if len(node.DependsOn) > 0 {
			line += " after: " + strings.Join(node.DependsOn, ", ")
		}
		lines = append(lines, line)
	}
	return lines
}
