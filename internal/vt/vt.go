package vt

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/shuymn/kastty/internal/vt/ghostty"
)

const cellWidthPx, cellHeightPx = 8, 16

const oscForeground, oscBackground, oscCursor = 10, 11, 12

const defaultCursorStyle = 2

var errUnexpectedFormat = errors.New("alternate screen output has no tab stops")

type Mirror struct {
	term *ghostty.Terminal
}

func New(cols, rows, scrollbackLines int) (*Mirror, error) {
	term, err := ghostty.New(size(cols, rows), uint(scrollbackLines))
	if err != nil {
		return nil, err
	}
	return &Mirror{term: term}, nil
}

func (m *Mirror) Write(p []byte) ([]byte, bool) {
	return m.term.Write(p)
}

func (m *Mirror) Resize(cols, rows int) ([]byte, error) {
	return m.term.Resize(size(cols, rows))
}

func (m *Mirror) Title() string {
	title, err := m.term.Title()
	if err != nil {
		return ""
	}
	return title
}

func (m *Mirror) Snapshot() ([]byte, error) {
	screens, err := m.formatScreens()
	if err != nil {
		return nil, fmt.Errorf("format screens: %w", err)
	}
	if title := m.Title(); title != "" {
		screens = fmt.Appendf(screens, "\x1b]2;%s\x1b\\", stripControls(title))
	}
	colors, err := m.term.Colors()
	if err != nil {
		return nil, fmt.Errorf("read colors: %w", err)
	}
	screens = appendColor(screens, oscForeground, colors.Foreground)
	screens = appendColor(screens, oscBackground, colors.Background)
	screens = appendColor(screens, oscCursor, colors.Cursor)
	style, err := m.term.CursorStyle()
	if err != nil {
		return nil, fmt.Errorf("read cursor style: %w", err)
	}
	if style != defaultCursorStyle {
		screens = fmt.Appendf(screens, "\x1b[%d q", style)
	}
	return m.term.AppendContinuation(screens)
}

func (m *Mirror) PlainText() (string, error) {
	text, err := m.withPrimary(func(t *ghostty.Terminal) ([]byte, error) {
		return t.FormatPlain(true)
	})
	if err != nil {
		return "", err
	}
	var out strings.Builder
	out.Grow(len(text) + 1)
	lastNonBlank := 0
	for line := range bytes.Lines(text) {
		line = bytes.TrimRight(line, " \t\n")
		out.Write(line)
		out.WriteByte('\n')
		if len(line) != 0 {
			lastNonBlank = out.Len()
		}
	}
	return out.String()[:lastNonBlank], nil
}

func (m *Mirror) Close() {
	m.term.Close()
}

func (m *Mirror) formatScreens() ([]byte, error) {
	unwrap, err := m.term.PrivateMode(ghostty.ModeWraparound)
	if err != nil {
		return nil, fmt.Errorf("read wraparound: %w", err)
	}
	return m.withPrimary(func(primary *ghostty.Terminal) ([]byte, error) {
		first, err := primary.FormatVT(unwrap)
		if err != nil || primary == m.term {
			return first, err
		}
		alternate, err := m.term.FormatVT(unwrap)
		if err != nil {
			return nil, err
		}
		return joinScreens(first, alternate)
	})
}

func (m *Mirror) withPrimary(format func(*ghostty.Terminal) ([]byte, error)) ([]byte, error) {
	alternate, err := m.term.OnAlternateScreen()
	if err != nil {
		return nil, err
	}
	if !alternate {
		return format(m.term)
	}
	primary, err := m.term.Clone()
	if err != nil {
		return nil, fmt.Errorf("copy terminal: %w", err)
	}
	defer primary.Close()
	primary.Write([]byte("\x1b[?1049l"))
	return format(primary)
}

// The formatter enters the alternate screen before setting tab stops and assumes a fresh pen and scroll region.
func joinScreens(primary, alternate []byte) ([]byte, error) {
	const (
		tabStops  = "\x1b[3g"
		resetPen  = "\x1b[0m\x1b]8;;\x1b\\\x1b(B\x1b)B\x1b*B\x1b+B\x0f"
		resetArea = "\x1b[r"
	)
	modes, content, found := bytes.Cut(alternate, []byte(tabStops))
	if !found {
		return nil, errUnexpectedFormat
	}
	return bytes.Join(
		[][]byte{primary, modes, []byte(resetPen + resetArea + tabStops), content},
		nil,
	), nil
}

func size(cols, rows int) ghostty.Size {
	return ghostty.Size{
		//nolint:gosec // G115: callers pass sizes within protocol.MaxDimension
		Cols: uint16(cols),
		//nolint:gosec // G115: callers pass sizes within protocol.MaxDimension
		Rows:       uint16(rows),
		CellWidth:  cellWidthPx,
		CellHeight: cellHeightPx,
	}
}

func appendColor(dst []byte, osc int, color *ghostty.RGB) []byte {
	if color == nil {
		return dst
	}
	return fmt.Appendf(dst, "\x1b]%d;rgb:%02x/%02x/%02x\x1b\\", osc, color.R, color.G, color.B)
}

func stripControls(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return -1
		}
		return r
	}, s)
}
