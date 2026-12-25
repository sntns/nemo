package records

import "encoding/json"

// Encode returns the document in JSON. To save it, call RemoveUnusedBundles
// before.
func (s *StackRecords) Encode() ([]byte, error) {
	return json.MarshalIndent(s, "", "  ")
}
