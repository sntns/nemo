package drivertest

import (
	"context"
	"io"
	"sync"
)

// fakeLog is the log of an installer. A reader waits for the next lines until
// the log is closed.
type fakeLog struct {
	mu      sync.Mutex
	changed *sync.Cond
	data    []byte
	closed  bool
}

func newFakeLog() *fakeLog {
	log := &fakeLog{}
	log.changed = sync.NewCond(&log.mu)
	return log
}

func (l *fakeLog) write(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.data = append(l.data, text...)
	l.changed.Broadcast()
}

func (l *fakeLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	l.changed.Broadcast()
}

func (l *fakeLog) newReader(ctx context.Context) io.ReadCloser {
	context.AfterFunc(ctx, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.changed.Broadcast()
	})
	return io.NopCloser(&fakeLogReader{
		ctx: ctx,
		log: l,
	})
}

type fakeLogReader struct {
	ctx      context.Context
	log      *fakeLog
	position int
}

func (r *fakeLogReader) Read(buffer []byte) (int, error) {
	r.log.mu.Lock()
	defer r.log.mu.Unlock()
	for r.position == len(r.log.data) {
		if r.log.closed {
			return 0, io.EOF
		}
		if err := r.ctx.Err(); err != nil {
			return 0, err
		}
		r.log.changed.Wait()
	}
	readCount := copy(buffer, r.log.data[r.position:])
	r.position += readCount
	return readCount, nil
}
