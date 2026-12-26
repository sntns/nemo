package planner

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/records"
)

// DigestParameters returns a digest of the parameters of a run. It has the version of
// a secret and not its value. It only has the name of a parameter that comes from
// another installation, because its value may not be known yet.
func DigestParameters(parameters map[string]records.InputValue, dependencySources map[string]string) string {
	digestedParameters := map[string]records.InputValue{}
	for parameterName := range dependencySources {
		digestedParameters[parameterName] = records.InputValue{}
	}
	maps.Copy(digestedParameters, parameters)

	hash := sha256.New()
	for _, parameterName := range slices.Sorted(maps.Keys(digestedParameters)) {
		parameter := digestedParameters[parameterName]
		fmt.Fprintf(hash, "%s\x00", parameterName)
		if parameter.Value != nil {
			fmt.Fprintf(hash, "v%s\x00", *parameter.Value)
		} else {
			fmt.Fprintf(hash, "s@%s\x00", parameter.Version)
		}
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil))
}
