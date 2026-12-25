package session

import (
	"context"
	"slices"
	"sync"

	"github.com/shuymn/kastty/internal/protocol"
)

const maxCoalescedBytes = 1 << 20

type frame struct {
	binary    bool
	data      []byte
	droppable bool
}

type View struct {
	s      *Session
	conn   Conn
	ctx    context.Context //nolint:containedctx // the writer's lifetime; stop cancels pending writes
	cancel context.CancelFunc
	wake   chan struct{}

	lastSize *protocol.Size
	active   uint64

	mu              sync.Mutex
	queue           []frame
	queuedLiveBytes int
	lagging         bool
	closing         bool
	stopped         bool
}

func newView(s *Session, conn Conn) *View {
	ctx, cancel := context.WithCancel(context.Background())
	return &View{s: s, conn: conn, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1)}
}

func (v *View) notify() {
	select {
	case v.wake <- struct{}{}:
	default:
	}
}

func (v *View) enqueue(f frame) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.stopped || v.closing {
		return
	}
	if f.droppable {
		if v.lagging {
			return
		}
		if v.queuedLiveBytes+len(f.data) > v.s.highWater {
			v.lagging = true
			v.queue = slices.DeleteFunc(v.queue, func(q frame) bool { return q.droppable })
			v.queuedLiveBytes = 0
			v.notify()
			return
		}
		v.queuedLiveBytes += len(f.data)
	}
	v.queue = append(v.queue, f)
	v.notify()
}

func (v *View) resume(frames ...frame) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.stopped || v.closing {
		return
	}
	v.lagging = false
	v.queue = append(v.queue, frames...)
	v.notify()
}

func (v *View) isLagging() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.lagging
}

func (v *View) closeAfterFlush() {
	v.mu.Lock()
	v.closing = true
	v.mu.Unlock()
	v.notify()
}

func (v *View) stop() {
	v.mu.Lock()
	v.stopped = true
	v.queue = nil
	v.mu.Unlock()
	v.cancel()
}

func (v *View) fail() {
	v.stop()
	_ = v.conn.Close()
}

func (v *View) run() {
	for {
		v.mu.Lock()
		for len(v.queue) == 0 {
			switch {
			case v.stopped:
				v.mu.Unlock()
				return
			case v.closing:
				v.stopped = true
				v.mu.Unlock()
				_ = v.conn.Close()
				return
			case v.lagging:
				v.mu.Unlock()
				if !v.s.resync(v) {
					select {
					case <-v.wake:
					case <-v.ctx.Done():
					}
				}
				v.mu.Lock()
				continue
			}
			v.mu.Unlock()
			select {
			case <-v.wake:
			case <-v.ctx.Done():
			}
			v.mu.Lock()
		}
		batch := v.queue
		v.queue = nil
		v.queuedLiveBytes = 0
		v.mu.Unlock()

		for len(batch) > 0 {
			var f frame
			f, batch = coalesce(batch)
			if err := v.conn.Write(v.ctx, f.binary, f.data); err != nil {
				v.fail()
				return
			}
		}
	}
}

func coalesce(batch []frame) (frame, []frame) {
	f := batch[0]
	n := 1
	if f.binary {
		size := len(f.data)
		for n < len(batch) && batch[n].binary && size+len(batch[n].data) <= maxCoalescedBytes {
			size += len(batch[n].data)
			n++
		}
		if n > 1 {
			data := make([]byte, 0, size)
			for _, g := range batch[:n] {
				data = append(data, g.data...)
			}
			f = frame{binary: true, data: data}
		}
	}
	return f, batch[n:]
}
