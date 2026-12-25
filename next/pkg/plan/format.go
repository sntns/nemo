package plan

import (
	"fmt"
	"strings"
	"text/tabwriter"
)

// NodeTitle returns the name of a node for the user, such as "api", "network
// shop_default" or "image shop/api".
func (p *Plan) NodeTitle(node Node) string {
	switch node.Kind {
	case KindInstallation:
		return node.Name
	case KindImage:
		imageNames := ImageNameFormatter{}
		for _, plannedNode := range p.Nodes {
			if plannedNode.Kind == KindImage {
				imageNames.AddImage(plannedNode.Name)
			}
		}
		return fmt.Sprintf("%s %s", node.Kind, imageNames.FormatImage(node.Name))
	default:
		return fmt.Sprintf("%s %s", node.Kind, node.Name)
	}
}

// String returns the text of the plan for the user. It has one line for all the
// images to load, a line for each other node, then the notes and the warnings.
func (p *Plan) String() string {
	var table strings.Builder
	tableWriter := tabwriter.NewWriter(&table, 0, 0, 2, ' ', 0)
	loadedImageCount := 0
	for _, node := range p.Nodes {
		if node.Action == ActionLoad {
			loadedImageCount++
		}
	}
	if loadedImageCount == 1 {
		fmt.Fprintf(tableWriter, "  %s\t%s\tthe target does not have it\n", FormatImageCount(loadedImageCount), ActionLoad)
	}
	if loadedImageCount > 1 {
		fmt.Fprintf(tableWriter, "  %s\t%s\tthe target does not have them\n", FormatImageCount(loadedImageCount), ActionLoad)
	}
	for _, node := range p.Nodes {
		if node.Action != ActionLoad {
			fmt.Fprintf(tableWriter, "  %s\t%s\t%s\n", p.NodeTitle(node), node.Action, node.DescribeAction())
		}
	}
	tableWriter.Flush()

	var text strings.Builder
	// The columns are aligned with spaces, so a line without a description ends
	// with spaces.
	for line := range strings.Lines(table.String()) {
		text.WriteString(strings.TrimRight(line, " \n") + "\n")
	}
	for _, note := range p.Notes {
		fmt.Fprintf(&text, "note: %s\n", note.Error())
	}
	for _, warning := range p.Warnings {
		fmt.Fprintf(&text, "warning: %s\n", warning.Error())
	}
	return text.String()
}
