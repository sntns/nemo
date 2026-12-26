package engine

import (
	"context"

	"github.com/sntns/nemo/next/pkg/records"
)

// GetRecords reads the records of a stack, without the bundles. It does not take the
// lock, and returns nil if there are no records. The texts are sanitized, except the
// values of the parameters and of the outputs.
func (e *Engine) GetRecords(ctx context.Context, stack Stack) (_ *records.StackRecords, _ RecordsInfo, err error) {
	defer sanitizeError(&err)
	recordsBackend, recordsInfo, err := e.openRecords(stack)
	if err != nil {
		return nil, RecordsInfo{}, err
	}
	stackRecords, err := e.newRecordsStore(recordsBackend, stack.name(), nil).Load(ctx)
	if err != nil {
		return nil, recordsInfo, err
	}
	if stackRecords == nil {
		return nil, recordsInfo, nil
	}
	stackRecords.SelectTarget(stack.TargetID)
	stackRecords.Bundles = nil
	return sanitizeValue(stackRecords), recordsInfo, nil
}
