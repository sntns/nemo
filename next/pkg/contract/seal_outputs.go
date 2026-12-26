package contract

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// The Kubernetes driver reads the outputs in the log of the installer. It gives
// these to gill entrypoint, which runs the installer and then prints the sealed
// outputs.
const (
	// OutputsRunEnv is the environment variable that has the ID of the run.
	OutputsRunEnv = "NEMO_RUN"
	// OutputsEnv is the environment variable that has the paths of the outputs:
	// a JSON object with the path of each output by its name.
	OutputsEnv = "NEMO_OUTPUTS"
	// RunKeyPath is the path of the key of the run, which gill entrypoint seals the
	// outputs with. It removes the file after it has read it.
	RunKeyPath = "/nemo/bin/key"
	// OutputChunkSize is the maximum number of bytes of an output in one line.
	// The sealed line then has less than 8 KiB.
	OutputChunkSize = 5 << 10
)

const (
	// outputChunkPrefix starts the line of a chunk. After it come the header in
	// base64, a space, and the sealed chunk.
	outputChunkPrefix = "::nemo-output:: "
	// outputSummaryPrefix starts the last line. After it comes the sealed
	// summary.
	outputSummaryPrefix = "::nemo-outputs:: "
)

// outputChunkHeader identifies the chunk of a line: its output, its index, and
// the number of chunks of this output.
type outputChunkHeader struct {
	Output string `json:"o"`
	Index  int    `json:"i"`
	Count  int    `json:"n"`
}

// outputSummary has the number of chunks and the MAC of each output, by its name.
type outputSummary struct {
	Counts map[string]int    `json:"counts"`
	MACs   map[string]string `json:"macs"`
}

// outputKeys has the two keys that are derived from the key of a run.
type outputKeys struct {
	// sealKey encrypts the chunks and the summary.
	sealKey []byte
	// macKey authenticates the whole value of each output.
	macKey []byte
}

func newOutputKeys(runKey []byte) (outputKeys, error) {
	if len(runKey) == 0 {
		return outputKeys{}, errors.New("the key to encrypt the outputs is missing")
	}
	sealKey, err := hkdf.Key(sha256.New, runKey, nil, "nemo outputs seal", 32)
	if err != nil {
		return outputKeys{}, err
	}
	macKey, err := hkdf.Key(sha256.New, runKey, nil, "nemo outputs mac", 32)
	if err != nil {
		return outputKeys{}, err
	}
	return outputKeys{
		sealKey: sealKey,
		macKey:  macKey,
	}, nil
}

// SealOutputs returns the lines that gill entrypoint prints for the outputs of
// a run. Each output is cut into chunks, one per line. A chunk is sealed
// together with the ID of the run, the name of the output, the index of the chunk and the
// number of chunks. The last line has the number of chunks and the MAC of each
// output, so that the reader knows what is missing.
func SealOutputs(runKey []byte, runID string, outputs map[string][]byte) ([]string, error) {
	keys, err := newOutputKeys(runKey)
	if err != nil {
		return nil, err
	}

	lines := []string{}
	summary := outputSummary{
		Counts: map[string]int{},
		MACs:   map[string]string{},
	}
	for _, name := range slices.Sorted(maps.Keys(outputs)) {
		value := outputs[name]
		// An empty output has one chunk, which is empty.
		chunkCount := max(1, (len(value)+OutputChunkSize-1)/OutputChunkSize)
		for chunkIndex := range chunkCount {
			chunkStart := chunkIndex * OutputChunkSize
			chunkEnd := min(chunkStart+OutputChunkSize, len(value))
			chunk := value[chunkStart:chunkEnd]

			header := outputChunkHeader{
				Output: name,
				Index:  chunkIndex,
				Count:  chunkCount,
			}
			headerData, err := json.Marshal(header)
			if err != nil {
				return nil, err
			}
			sealedChunk, err := SealValue(keys.sealKey, chunk, formatChunkAssociatedData(runID, header))
			if err != nil {
				return nil, err
			}
			lines = append(lines, outputChunkPrefix+base64.StdEncoding.EncodeToString(headerData)+" "+sealedChunk)
		}
		summary.Counts[name] = chunkCount
		summary.MACs[name] = computeOutputMAC(keys.macKey, name, value)
	}

	summaryData, err := json.Marshal(summary)
	if err != nil {
		return nil, err
	}
	sealedSummary, err := SealValue(keys.sealKey, summaryData, formatSummaryAssociatedData(runID))
	if err != nil {
		return nil, err
	}
	lines = append(lines, outputSummaryPrefix+sealedSummary)
	return lines, nil
}

// formatChunkAssociatedData returns the associated data of a chunk: the ID of its
// run and its place in its output. A chunk that somebody moves to another place cannot
// be opened.
func formatChunkAssociatedData(runID string, header outputChunkHeader) []byte {
	parts := []string{
		runID,
		header.Output,
		strconv.Itoa(header.Index),
		strconv.Itoa(header.Count),
	}
	return []byte(strings.Join(parts, "\x00"))
}

func formatSummaryAssociatedData(runID string) []byte {
	return []byte(runID + "\x00" + "end")
}

func computeOutputMAC(macKey []byte, name string, value []byte) string {
	mac := hmac.New(sha256.New, macKey)
	mac.Write([]byte(name))
	mac.Write([]byte{0})
	mac.Write(value)
	return hex.EncodeToString(mac.Sum(nil))
}
