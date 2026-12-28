package docker

import (
	"math"
	"strconv"
)

// NanoCPUs converts a number of CPUs to billionths of a CPU, the unit of Docker.
func NanoCPUs(cpus float32) int64 {
	// As a float64, the float32 0.1 is 0.100000001490116. Its text is what the
	// compose file has.
	cpusText := strconv.FormatFloat(float64(cpus), 'f', -1, 32)
	exactCPUs, _ := strconv.ParseFloat(cpusText, 64) //nolint:errcheck // it is the text of a number
	return int64(math.Round(exactCPUs * 1e9))
}
