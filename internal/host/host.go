package host

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/shuymn/kastty/internal/editor"
	"github.com/shuymn/kastty/internal/protocol"
	"github.com/shuymn/kastty/internal/session"
)

const MainID = "main"

//nolint:staticcheck // ST1005: they are sentences shown to the user as is
var (
	ErrEditorOpen     = errors.New("An editor overlay is already open")
	ErrNoEditor       = errors.New("No editor configured: set $VISUAL or $EDITOR")
	ErrNotMainSession = errors.New("The editor can only be opened from the main terminal")
	ErrShuttingDown   = errors.New("kastty is shutting down")
	errEditorFile     = errors.New("Failed to create editor temporary file")
	errEditorLaunch   = errors.New("Failed to launch editor")
)

const editorScrollback = 1000

const defaultEditorAttachTimeout = 10 * time.Second

var initialSize = protocol.Size{Cols: 80, Rows: 24} //nolint:mnd // the classic terminal size

type Config struct {
	Argv                []string
	Env                 []string
	View                protocol.ViewConfig
	TempDir             string
	Getenv              func(string) string
	EditorAttachTimeout time.Duration
	Logger              *log.Logger
}

type Host struct {
	cfg     Config
	main    *session.Session
	reapers sync.WaitGroup

	mu         sync.Mutex
	sessions   map[string]*session.Session
	editorOpen bool
	editorSeq  int
	closing    bool
}

func Start(cfg Config) (*Host, error) {
	if cfg.Getenv == nil {
		cfg.Getenv = os.Getenv
	}
	if cfg.TempDir == "" {
		cfg.TempDir = os.TempDir()
	}
	if cfg.EditorAttachTimeout == 0 {
		cfg.EditorAttachTimeout = defaultEditorAttachTimeout
	}
	if cfg.Logger == nil {
		cfg.Logger = log.New(os.Stderr, "kastty: ", 0)
	}
	main, err := session.Start(session.Options{
		ID:         MainID,
		Kind:       protocol.KindMain,
		Argv:       cfg.Argv,
		Env:        cfg.Env,
		Size:       initialSize,
		Scrollback: cfg.View.Scrollback,
		View:       cfg.View,
	})
	if err != nil {
		return nil, err
	}
	return &Host{cfg: cfg, main: main, sessions: map[string]*session.Session{MainID: main}}, nil
}

func (h *Host) Main() *session.Session { return h.main }

func (h *Host) Session(id string) *session.Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sessions[id]
}

func (h *Host) OpenEditor(from *session.Session) (string, error) {
	if from.Kind() != protocol.KindMain {
		return "", ErrNotMainSession
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closing {
		return "", ErrShuttingDown
	}
	if h.editorOpen {
		return "", ErrEditorOpen
	}
	command, ok := editor.Resolve(h.cfg.Getenv)
	if !ok {
		return "", ErrNoEditor
	}
	text, err := h.main.PlainText()
	if err != nil {
		h.cfg.Logger.Printf("editor: read terminal text: %v", err)
		return "", errEditorFile
	}
	path, err := editor.WriteTemp(h.cfg.TempDir, text)
	if err != nil {
		h.cfg.Logger.Printf("editor: %v", err)
		return "", errEditorFile
	}
	h.editorSeq++
	id := fmt.Sprintf("editor-%d", h.editorSeq)
	var ed *session.Session
	ed, err = session.Start(session.Options{
		ID:         id,
		Kind:       protocol.KindEditor,
		Argv:       editor.Argv(command, path),
		Env:        h.cfg.Env,
		Size:       h.main.Size(),
		Scrollback: editorScrollback,
		View:       h.cfg.View,
		OnIdle:     func() { go ed.Kill() },
	})
	if err != nil {
		h.removeTemp(path)
		h.cfg.Logger.Printf("editor: launch: %v", err)
		return "", errEditorLaunch
	}
	h.sessions[id] = ed
	h.editorOpen = true
	h.reapers.Add(1)
	go h.reapEditor(ed, path)
	time.AfterFunc(h.cfg.EditorAttachTimeout, func() {
		if !ed.WasAttached() {
			ed.Kill()
		}
	})
	return id, nil
}

func (h *Host) Shutdown(grace time.Duration) {
	h.mu.Lock()
	h.closing = true
	sessions := slices.Collect(maps.Values(h.sessions))
	h.mu.Unlock()

	var wg sync.WaitGroup
	for _, s := range sessions {
		wg.Go(func() {
			select {
			case <-s.Done():
			default:
				s.Kill()
			}
			<-s.Done()
			ctx, cancel := context.WithTimeout(context.Background(), grace)
			defer cancel()
			s.WaitViews(ctx)
		})
	}
	wg.Wait()
	h.reapers.Wait()
}

func (h *Host) reapEditor(ed *session.Session, path string) {
	<-ed.Done()
	h.removeTemp(path)
	h.reapers.Done()
	h.mu.Lock()
	h.editorOpen = false
	h.mu.Unlock()
	forget := func() {
		h.mu.Lock()
		delete(h.sessions, ed.ID())
		h.mu.Unlock()
	}
	if ed.WasAttached() {
		forget()
		return
	}
	time.AfterFunc(h.cfg.EditorAttachTimeout, forget)
}

func (h *Host) removeTemp(path string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		h.cfg.Logger.Printf("editor: remove %s: %v", path, err)
	}
}
