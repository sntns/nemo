package kubernetes

import (
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// logPosition is the place of the last line read in the log of a container.
//
// A log can only be opened again at a second, and not at a line. So the lines that
// were already read in that second come again, and must be skipped. They are
// counted and not compared, because the lines of stdout and stderr may come again
// in another order.
type logPosition struct {
	lastLineTime time.Time
	// lastSecondLineCount is the number of lines read in the second of
	// lastLineTime.
	lastSecondLineCount int
	// skippableLineCount is the number of lines of the open log that may be lines
	// that come again.
	skippableLineCount int
}

// prepareOpening returns the second to open the log at, or nil for its start.
func (p *logPosition) prepareOpening() *metav1.Time {
	p.skippableLineCount = p.lastSecondLineCount
	if p.lastLineTime.IsZero() {
		return nil
	}
	return &metav1.Time{Time: p.lastLineTime.Truncate(time.Second)}
}

// moveTo moves the position to a line that was just read. It returns false if the
// line was already read before the log was opened again.
func (p *logPosition) moveTo(lineTime time.Time) bool {
	if p.skippableLineCount > 0 && !lineTime.After(p.lastLineTime) {
		p.skippableLineCount--
		return false
	}
	p.skippableLineCount = 0

	lineSecond := lineTime.Truncate(time.Second)
	lastSecond := p.lastLineTime.Truncate(time.Second)
	if lineSecond.After(lastSecond) {
		p.lastSecondLineCount = 1
	}
	if lineSecond.Equal(lastSecond) {
		p.lastSecondLineCount++
	}
	if lineTime.After(p.lastLineTime) {
		p.lastLineTime = lineTime
	}
	return true
}
