package plan

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// DescribeDifference returns the first difference between this plan, which the
// user reviewed, and a newer plan of the same command. It is empty if both do the
// same.
//
// It does not compare the causes of the nodes. It does not compare the images to
// load either, because an up of another stack may have loaded some of them since.
func (p *Plan) DescribeDifference(newerPlan *Plan) string {
	for _, node := range slices.Concat(p.Nodes, newerPlan.Nodes) {
		if node.Action == ActionLoad {
			continue
		}
		// If a plan does not have the node, Node returns an empty one, whose action
		// is empty.
		reviewedNode, _ := p.Node(node.ID)
		newerNode, _ := newerPlan.Node(node.ID)
		nodeTitle := p.NodeTitle(node)
		if reviewedNode.Action != newerNode.Action {
			return fmt.Sprintf("the action on %s was %s and is now %s", nodeTitle, cmp.Or(reviewedNode.Action, "nothing"), cmp.Or(newerNode.Action, "nothing"))
		}
		if reviewedNode.ParametersDigest != newerNode.ParametersDigest {
			return fmt.Sprintf("the parameters of %s changed", nodeTitle)
		}
		if reviewedNode.encodeForComparison() != newerNode.encodeForComparison() {
			return fmt.Sprintf("the details of the action on %s changed", nodeTitle)
		}
	}
	return ""
}

// encodeForComparison returns all the fields of a node in JSON, except its causes
// and the images that it depends on. A new field of Node is then also compared.
func (n Node) encodeForComparison() string {
	n.Causes = nil
	n.DependsOn = slices.DeleteFunc(slices.Clone(n.DependsOn), func(nodeID string) bool {
		return strings.HasPrefix(nodeID, loadNodePrefix)
	})
	document, _ := json.Marshal(n) //nolint:errcheck // a Node is always valid JSON
	return string(document)
}
