package main

import (
	"io"
	"sync"
)

// termQueue buffers terminal output from the WebSocket reader for the
// terminal's reader goroutine, so a burst of output never blocks the
// connection's event dispatch.
type termQueue struct {
	mu     sync.Mutex
	cond   *sync.Cond
	buf    []byte
	closed bool
}

func newTermQueue() *termQueue {
	q := &termQueue{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *termQueue) push(data []byte) {
	if len(data) == 0 {
		return
	}
	q.mu.Lock()
	if !q.closed {
		q.buf = append(q.buf, data...)
		q.cond.Signal()
	}
	q.mu.Unlock()
}

func (q *termQueue) Read(p []byte) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.buf) == 0 && !q.closed {
		q.cond.Wait()
	}
	if len(q.buf) == 0 {
		return 0, io.EOF
	}
	n := copy(p, q.buf)
	q.buf = q.buf[n:]
	if len(q.buf) == 0 {
		q.buf = nil
	}
	return n, nil
}

func (q *termQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.cond.Broadcast()
	q.mu.Unlock()
}

// remoteTermConn is the client end of a terminal running on the server: the
// terminal emulator reads the server's shell output from it and writes keys
// and resizes to it.
type remoteTermConn struct {
	rc *remoteClient
	id string
	q  *termQueue

	mu       sync.Mutex
	closed   bool
	closeOne sync.Once
}

func newRemoteTermConn(rc *remoteClient, id string) *remoteTermConn {
	return &remoteTermConn{rc: rc, id: id, q: newTermQueue()}
}

func (t *remoteTermConn) push(data []byte) {
	t.q.push(data)
}

func (t *remoteTermConn) exit(code int) {
	t.closeOne.Do(func() {
		t.mu.Lock()
		t.closed = true
		t.mu.Unlock()
		t.q.close()
	})
}

func (t *remoteTermConn) closeLocal() {
	t.closeOne.Do(func() {
		t.mu.Lock()
		t.closed = true
		t.mu.Unlock()
		t.q.close()
	})
}

func (t *remoteTermConn) Closed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed
}

func (t *remoteTermConn) Read(p []byte) (int, error) {
	return t.q.Read(p)
}

func (t *remoteTermConn) Write(p []byte) (int, error) {
	if t.Closed() {
		return 0, io.ErrClosedPipe
	}
	data := append([]byte(nil), p...)
	if err := t.rc.conn.notify("term_write", termWriteParams{ID: t.id, Data: data}); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (t *remoteTermConn) Resize(cols, rows int) error {
	return t.ResizePixels(cols, rows, 0, 0)
}

func (t *remoteTermConn) ResizePixels(cols, rows, cellWidth, cellHeight int) error {
	if t.Closed() {
		return nil
	}
	return t.rc.conn.notify("term_resize", termResizeParams{
		ID: t.id, Cols: cols, Rows: rows, CellW: cellWidth, CellH: cellHeight,
	})
}

func (t *remoteTermConn) Close() error {
	t.closeOne.Do(func() {
		t.mu.Lock()
		t.closed = true
		t.mu.Unlock()
		t.q.close()
		t.rc.forgetTerm(t.id)
		_ = t.rc.conn.notify("term_close", termKeyParams{ID: t.id})
	})
	return nil
}
