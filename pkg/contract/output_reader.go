package contract

import (
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
)

// OutputReader reads the lines of SealOutputs in the log of an installer, and
// puts the outputs together again.
type OutputReader struct {
	runID string
	keys  outputKeys
	// chunks has the chunks read so far, by the name of the output, then by
	// index.
	chunks map[string]map[int][]byte
	// chunkCounts has the number of chunks of each output, as the chunks
	// declare it.
	chunkCounts map[string]int
	// summary is the content of the last line. It is nil until that line is read.
	summary *outputSummary
}

// NewOutputReader returns a reader of the outputs that were sealed for a run.
func NewOutputReader(runKey []byte, runID string) *OutputReader {
	keys, err := newOutputKeys(runKey)
	if err != nil {
		// Without a key, no line can be opened, so every output is lost.
		keys = outputKeys{}
	}
	return &OutputReader{
		runID:       runID,
		keys:        keys,
		chunks:      map[string]map[int][]byte{},
		chunkCounts: map[string]int{},
	}
}

// IsSealedOutput reports whether a line of the log comes from SealOutputs. nemo
// does not show such a line.
func IsSealedOutput(line string) bool {
	return strings.HasPrefix(line, outputChunkPrefix) || strings.HasPrefix(line, outputSummaryPrefix)
}

// AddLine gives the reader the next line of the log. A line that cannot be opened
// is ignored, and CollectOutputs then reports its output as lost.
func (r *OutputReader) AddLine(line string) {
	line = strings.TrimRight(line, "\r\n")

	sealedSummary, ok := strings.CutPrefix(line, outputSummaryPrefix)
	if ok {
		summaryData, err := OpenValue(r.keys.sealKey, sealedSummary, formatSummaryAssociatedData(r.runID))
		if err != nil {
			return
		}
		var summary outputSummary
		if err := json.Unmarshal(summaryData, &summary); err != nil {
			return
		}
		r.summary = &summary
		return
	}

	chunkLine, ok := strings.CutPrefix(line, outputChunkPrefix)
	if !ok {
		return
	}
	encodedHeader, sealedChunk, _ := strings.Cut(chunkLine, " ")
	headerData, err := base64.StdEncoding.DecodeString(encodedHeader)
	if err != nil {
		return
	}
	var header outputChunkHeader
	if err := json.Unmarshal(headerData, &header); err != nil {
		return
	}
	if header.Count < 1 || header.Index < 0 || header.Index >= header.Count {
		return
	}
	chunk, err := OpenValue(r.keys.sealKey, sealedChunk, formatChunkAssociatedData(r.runID, header))
	if err != nil {
		return
	}
	if r.chunks[header.Output] == nil {
		r.chunks[header.Output] = map[int][]byte{}
	}
	r.chunks[header.Output][header.Index] = chunk
	r.chunkCounts[header.Output] = header.Count
}

// IsComplete reports whether the last line of SealOutputs was read.
func (r *OutputReader) IsComplete() bool {
	return r.summary != nil
}

// CollectOutputs returns the declared outputs that were read completely, and
// the names of those that were lost. It checks them against the last line. An
// output that the bundle did not write is in neither.
func (r *OutputReader) CollectOutputs(declaredOutputs []string) (map[string][]byte, []string) {
	outputs := map[string][]byte{}
	var lostOutputs []string
	for _, name := range slices.Sorted(slices.Values(declaredOutputs)) {
		if r.summary == nil {
			lostOutputs = append(lostOutputs, name)
			continue
		}
		chunkCount, hasChunkCount := r.summary.Counts[name]
		chunks, ok := r.chunks[name]
		if !ok {
			if hasChunkCount {
				lostOutputs = append(lostOutputs, name)
			}
			continue
		}
		if chunkCount != r.chunkCounts[name] || chunkCount != len(chunks) {
			lostOutputs = append(lostOutputs, name)
			continue
		}

		var value []byte
		for chunkIndex := range chunkCount {
			value = append(value, chunks[chunkIndex]...)
		}
		mac := computeOutputMAC(r.keys.macKey, name, value)
		if !hmac.Equal([]byte(mac), []byte(r.summary.MACs[name])) {
			lostOutputs = append(lostOutputs, name)
			continue
		}
		outputs[name] = value
	}
	return outputs, lostOutputs
}
