package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/shuymn/kastty/internal/protocol"
	"github.com/shuymn/kastty/internal/pty"
	"github.com/shuymn/kastty/internal/vt"
)

const DefaultHighWater = 4 << 20

const maxPendingWrites = 256

const readBufferSize = 64 << 10

var ErrExited = errors.New("session has exited")

type Conn interface {
	Write(ctx context.Context, binary bool, data []byte) error
	Close() error
}

type Options struct {
	ID         string
	Kind       protocol.Kind
	Argv       []string
	Env        []string
	Size       protocol.Size
	Scrollback int
	View       protocol.ViewConfig
	HighWater  int
	OnIdle     func()
}

type Session struct {
	id        string
	kind      protocol.Kind
	viewCfg   protocol.ViewConfig
	highWater int
	onIdle    func()
	pty       *pty.PTY
	done      chan struct{}
	writers   sync.WaitGroup

	input chan ptyWrite

	mu       sync.Mutex
	vt       *vt.Mirror
	views    map[*View]struct{}
	driver   *View
	activity uint64
	size     protocol.Size
	title    string
	exitCode int
	attached bool
}

func Start(opts Options) (*Session, error) {
	mirror, err := vt.New(opts.Size.Cols, opts.Size.Rows, opts.Scrollback)
	if err != nil {
		return nil, err
	}
	p, err := pty.Start(opts.Argv, opts.Env, opts.Size.Cols, opts.Size.Rows)
	if err != nil {
		mirror.Close()
		return nil, err
	}
	s := &Session{
		id:        opts.ID,
		kind:      opts.Kind,
		viewCfg:   opts.View,
		highWater: opts.HighWater,
		onIdle:    opts.OnIdle,
		pty:       p,
		done:      make(chan struct{}),
		input:     make(chan ptyWrite, maxPendingWrites),
		vt:        mirror,
		views:     map[*View]struct{}{},
		size:      opts.Size,
	}
	if s.highWater <= 0 {
		s.highWater = DefaultHighWater
	}
	go s.readLoop()
	go s.writeLoop()
	return s, nil
}

func (s *Session) ID() string { return s.id }

func (s *Session) Kind() protocol.Kind { return s.kind }

func (s *Session) Done() <-chan struct{} { return s.done }

func (s *Session) ExitCode() int {
	<-s.done
	return s.exitCode
}

func (s *Session) Kill() { s.pty.Kill() }

func (s *Session) Size() protocol.Size {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.size
}

func (s *Session) PlainText() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vt == nil {
		return "", ErrExited
	}
	return s.vt.PlainText()
}

func (s *Session) Attach(conn Conn) (*View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vt == nil {
		return nil, ErrExited
	}
	snapshot, err := s.vt.Snapshot()
	if err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	v := newView(s, conn)
	v.enqueue(frame{data: protocol.EncodeHost(protocol.Attached{
		Session: protocol.SessionInfo{ID: s.id, Kind: s.kind},
		Size:    s.size,
		Title:   s.title,
		View:    s.viewCfg,
	})})
	v.enqueue(frame{binary: true, data: snapshot})
	s.views[v] = struct{}{}
	s.attached = true
	s.writers.Go(v.run)
	return v, nil
}

func (s *Session) WasAttached() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attached
}

func (s *Session) WaitViews(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		s.writers.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (s *Session) Detach(v *View) {
	s.mu.Lock()
	_, attached := s.views[v]
	delete(s.views, v)
	if s.driver == v {
		s.driver = nil
		if next := s.latestView(); next != nil && s.vt != nil {
			s.driver = next
			s.applySize(*next.lastSize)
		}
	}
	idle := attached && len(s.views) == 0 && s.vt != nil
	s.mu.Unlock()
	v.stop()
	if idle && s.onIdle != nil {
		s.onIdle()
	}
}

func (s *Session) Input(v *View, p []byte) {
	s.mu.Lock()
	if s.vt == nil {
		s.mu.Unlock()
		return
	}
	s.activity++
	v.active = s.activity
	if s.driver != v {
		s.driver = v
		if v.lastSize != nil {
			s.applySize(*v.lastSize)
		}
	}
	s.mu.Unlock()
	w := ptyWrite{data: p, done: make(chan struct{})}
	select {
	case s.input <- w:
	case <-s.done:
		return
	case <-v.ctx.Done():
		return
	}
	select {
	case <-w.done:
	case <-s.done:
	case <-v.ctx.Done():
	}
}

func (s *Session) Resize(v *View, size protocol.Size) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vt == nil {
		return
	}
	v.lastSize = &size
	s.activity++
	v.active = s.activity
	if s.driver == nil {
		s.driver = v
	}
	if s.driver == v {
		s.applySize(size)
	}
}

func (s *Session) Send(v *View, m protocol.HostMessage) {
	v.enqueue(frame{data: protocol.EncodeHost(m)})
}

func (s *Session) readLoop() {
	readDone := make(chan struct{})
	go s.pty.CloseAfterDrain(readDone)
	buf := make([]byte, readBufferSize)
	for {
		n, err := s.pty.Read(buf)
		if n > 0 {
			s.output(buf[:n])
		}
		if err != nil {
			break
		}
	}
	close(readDone)
	s.finish(s.pty.ExitCode())
}

func (s *Session) output(p []byte) {
	s.mu.Lock()
	replies, titleChanged := s.vt.Write(p)
	if len(s.views) > 0 {
		s.broadcastLive(frame{binary: true, data: bytes.Clone(p)})
	}
	if titleChanged {
		s.title = s.vt.Title()
		s.broadcastLive(frame{data: protocol.EncodeHost(protocol.Title{Title: s.title})})
	}
	s.mu.Unlock()
	s.reply(replies)
}

func (s *Session) reply(replies []byte) {
	if len(replies) == 0 {
		return
	}
	select {
	case s.input <- ptyWrite{data: replies}:
	default:
	}
}

func (s *Session) finish(code int) {
	s.mu.Lock()
	s.exitCode = code
	msg := protocol.EncodeHost(protocol.Exit{Code: code})
	var final []frame
	for v := range s.views {
		if v.isLagging() {
			if final == nil {
				snapshot, err := s.vt.Snapshot()
				if err != nil {
					go v.fail()
					continue
				}
				final = s.resyncFrames(snapshot)
			}
			v.resume(final...)
		}
		v.enqueue(frame{data: msg})
		v.closeAfterFlush()
	}
	s.vt.Close()
	s.vt = nil
	s.mu.Unlock()
	close(s.done)
}

func (s *Session) latestView() *View {
	var latest *View
	for v := range s.views {
		if v.lastSize != nil && (latest == nil || v.active > latest.active) {
			latest = v
		}
	}
	return latest
}

func (s *Session) applySize(size protocol.Size) {
	if size == s.size {
		return
	}
	s.size = size
	replies, _ := s.vt.Resize(size.Cols, size.Rows)
	_ = s.pty.Resize(size.Cols, size.Rows)
	s.reply(replies)
	s.broadcastLive(frame{data: protocol.EncodeHost(protocol.Resized{Size: size})})
}

func (s *Session) broadcastLive(f frame) {
	f.droppable = true
	for v := range s.views {
		v.enqueue(f)
	}
}

func (s *Session) resync(v *View) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vt == nil {
		return false
	}
	if _, attached := s.views[v]; !attached {
		return false
	}
	snapshot, err := s.vt.Snapshot()
	if err != nil {
		go v.fail()
		return false
	}
	v.resume(s.resyncFrames(snapshot)...)
	return true
}

func (s *Session) resyncFrames(snapshot []byte) []frame {
	return []frame{
		{data: protocol.EncodeHost(protocol.Resized{Size: s.size})},
		{data: protocol.EncodeHost(protocol.Title{Title: s.title})},
		{data: protocol.EncodeHost(protocol.Snapshot{})},
		{binary: true, data: snapshot},
	}
}

type ptyWrite struct {
	data []byte
	done chan struct{}
}

func (s *Session) writeLoop() {
	for {
		select {
		case w := <-s.input:
			_, _ = s.pty.Write(w.data)
			if w.done != nil {
				close(w.done)
			}
		case <-s.done:
			return
		}
	}
}
