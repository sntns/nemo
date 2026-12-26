package engine

import "github.com/sntns/nemo/next/pkg/plan"

// Result is what Up, Down or Apply did. They also return it with an *ApplyError.
type Result struct {
	Plan    *plan.Plan        `json:"plan"`
	Nodes   []plan.NodeResult `json:"nodes"`
	Serial  int64             `json:"serial"`
	Records RecordsInfo       `json:"records"`
}
