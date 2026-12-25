package vt

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shuymn/kastty/internal/pty"
	"github.com/shuymn/kastty/internal/vt/ghostty"
)

const (
	cols, rows     = 80, 24
	testScrollback = 10000
)

func newMirror(t *testing.T) *Mirror {
	t.Helper()
	m, err := New(cols, rows, testScrollback)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

type state struct {
	Text           string
	Cursor         ghostty.Cursor
	CursorStyle    int
	Alternate      bool
	Title          string
	Modes          map[uint16]bool
	ScrollbackRows int
	KittyFlags     uint8
	Palette        ghostty.Palette
}

var observedModes = []uint16{1, 6, 7, 25, 1000, 1002, 1003, 1004, 1006, 1049, 2004, 2027}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func observe(m *Mirror) state {
	s := state{
		Text:           strings.Join(rowsOf(m.term), "\n"),
		Cursor:         must(m.term.Cursor()),
		CursorStyle:    must(m.term.CursorStyle()),
		Alternate:      must(m.term.OnAlternateScreen()),
		Title:          m.Title(),
		Modes:          map[uint16]bool{},
		ScrollbackRows: must(m.term.ScrollbackRows()),
		KittyFlags:     must(m.term.KittyKeyboardFlags()),
		Palette:        must(m.term.Palette()),
	}
	for _, mode := range observedModes {
		s.Modes[mode] = must(m.term.PrivateMode(mode))
	}
	return s
}

func rowsOf(term *ghostty.Terminal) []string {
	lines := strings.Split(string(must(term.FormatPlain(false))), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func assertSameState(t *testing.T, want, got state) {
	t.Helper()
	if fmt.Sprintf("%+v", want) != fmt.Sprintf("%+v", got) {
		t.Fatalf("state differs\nwant %+v\n got %+v", want, got)
	}
}

func assertRoundTrip(t *testing.T, stream []byte) {
	t.Helper()
	orig := newMirror(t)
	orig.Write(stream)
	snap, err := orig.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	replay := newMirror(t)
	replay.Write(snap)
	assertSameState(t, observe(orig), observe(replay))

	again, err := replay.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	replay2 := newMirror(t)
	replay2.Write(again)
	if snap2, _ := replay2.Snapshot(); !bytes.Equal(again, snap2) {
		t.Fatalf("snapshot is not a fixed point (%d vs %d bytes)", len(again), len(snap2))
	}

	orig.Write([]byte("\x1b[?1049l"))
	replay.Write([]byte("\x1b[?1049l"))
	assertSameState(t, observe(orig), observe(replay))
}

func TestSnapshotRoundTrip(t *testing.T) {
	var styled bytes.Buffer
	for i := range 300 {
		fmt.Fprintf(
			&styled,
			"\x1b[38;5;%dm%03d \x1b[1;4;48;2;%d;%d;%dmstyled\x1b[0m 日本語テキスト 🧑‍💻 é\r\n",
			i%256,
			i,
			i%256,
			(i*7)%256,
			(i*13)%256,
		)
	}
	cases := map[string]string{
		"styled scrollback with CJK and emoji": styled.String(),
		"soft-wrapped lines": strings.Repeat(
			"あいうえおかきくけこ",
			30,
		) + "\r\n" + strings.Repeat(
			"x",
			200,
		) + "\r\nprompt$ ",
		"wide character at the right edge":      strings.Repeat("a", 79) + "漢字\r\n",
		"modes, scrolling region and title":     "\x1b[?1h\x1b[?2004h\x1b[?1000h\x1b[?1006h\x1b[?25l\x1b[5;20r\x1b[10;5Hinside region\x1b]2;my title\x07",
		"hyperlink":                             "\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\ after\r\n",
		"alternate screen over primary content": "primary 1\r\nprimary 2\r\n$ vim\x1b[?1049h\x1b[?1000h\x1b[2J\x1b[Halt content\x1b[5;10Hcursor",
		"alternate screen entered with a pen, line drawing and margins": strings.Repeat(
			"row\r\n",
			40,
		) +
			"\x1b[1;31m\x1b(0\x1b[5;10r\x1b[?1049h\x1b[H" + strings.Repeat(
			"qqq\r\n",
			8,
		) + "\x1b[0m\x1b(Bplain",
		"alternate screen with margins": "primary\x1b[?1049h\x1b[H" + strings.Repeat(
			"full\r\n",
			23,
		) +
			"last\x1b[3;12r\x1b[7;7H",
		"cursor style":                      "\x1b[5 q",
		"kitty keyboard flags per screen":   "\x1b[>1u\x1b[?1049h\x1b[>5u",
		"query in history":                  "before\r\n\x1b[6nafter\r\n",
		"blank rows below scrolled content": strings.Repeat("row\r\n", 40) + "\r\n\r\n\r\n",
		"scroll region after scrolled content": strings.Repeat(
			"row\r\n",
			40,
		) + "\x1b[2;10r\x1b[5;3H",
	}
	for name, stream := range cases {
		t.Run(name, func(t *testing.T) { assertRoundTrip(t, []byte(stream)) })
	}
}

func record(t *testing.T, keys []string, name string, args ...string) []byte {
	t.Helper()
	if _, err := exec.LookPath(name); err != nil {
		t.Skipf("%s not installed", name)
	}
	p, err := pty.Start(append([]string{name}, args...), os.Environ(), cols, rows)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var out bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 32*1024)
		for {
			n, err := p.Read(buf)
			mu.Lock()
			out.Write(buf[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	time.Sleep(400 * time.Millisecond)
	for _, k := range keys {
		_, _ = p.Write([]byte(k))
		time.Sleep(300 * time.Millisecond)
	}
	mu.Lock()
	recorded := bytes.Clone(out.Bytes())
	mu.Unlock()
	p.Kill()
	<-done
	return recorded
}

func TestSnapshotRoundTripRecordedPrograms(t *testing.T) {
	file := filepath.Join(t.TempDir(), "hosts.txt")
	if err := os.WriteFile(
		file,
		[]byte(strings.Repeat("127.0.0.1 localhost 日本語\n", 60)),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	t.Run("vim", func(t *testing.T) {
		assertRoundTrip(
			t,
			record(
				t,
				[]string{"10j", "\x1b:set nu\r"},
				"vim",
				"-u",
				"NONE",
				"-N",
				"-c",
				"set mouse=a",
				file,
			),
		)
	})
	t.Run("less", func(t *testing.T) { assertRoundTrip(t, record(t, []string{" "}, "less", file)) })
	t.Run(
		"fzf --height",
		func(t *testing.T) { assertRoundTrip(t, record(t, []string{"loc"}, "fzf", "--height", "40%")) },
	)
}

func TestWriteReturnsQueryRepliesOnce(t *testing.T) {
	m := newMirror(t)
	replies, _ := m.Write([]byte("abc\x1b[6n"))
	if got, want := string(replies), "\x1b[1;4R"; got != want {
		t.Fatalf("replies = %q, want %q", got, want)
	}
	if replies, _ := m.Write([]byte("more output")); replies != nil {
		t.Fatalf("unexpected replies %q", replies)
	}
}

func TestResizeReturnsTheInBandSizeReport(t *testing.T) {
	m := newMirror(t)
	if replies, err := m.Resize(100, 30); err != nil || replies != nil {
		t.Fatalf("Resize without mode 2048 = %q, %v; want no replies", replies, err)
	}
	m.Write([]byte("\x1b[?2048h"))
	replies, err := m.Resize(90, 20)
	if err != nil || !strings.HasPrefix(string(replies), "\x1b[48;20;90;") {
		t.Fatalf("Resize with mode 2048 = %q, %v; want the in-band size report", replies, err)
	}
}

func TestWriteReportsTitleChanges(t *testing.T) {
	m := newMirror(t)
	if _, changed := m.Write([]byte("plain")); changed {
		t.Fatal("title reported as changed without OSC 0/2")
	}
	if _, changed := m.Write([]byte("\x1b]2;日本語タイトル\x1b\\")); !changed {
		t.Fatal("title change not reported")
	}
	if got := m.Title(); got != "日本語タイトル" {
		t.Fatalf("Title() = %q", got)
	}
}

func TestSnapshotStripsControlsFromTitle(t *testing.T) {
	m := newMirror(t)
	m.Write([]byte("\x1b]2;bad\x07title\x1b\\"))
	snap, err := m.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(snap, []byte("\x1b]2;bad\x07")) {
		t.Fatalf("title escaped its OSC: %q", snap)
	}
}

func TestPlainTextJoinsWrapsAndUsesPrimaryScreen(t *testing.T) {
	m := newMirror(t)
	long := strings.Repeat("x", 100)
	m.Write([]byte("first   \r\n\r\n" + long + "\r\n\r\n\r\n"))
	m.Write([]byte("\x1b[?1049h\x1b[2Jeditor content"))
	got, err := m.PlainText()
	if err != nil {
		t.Fatal(err)
	}
	if want := "first\n\n" + long + "\n"; got != want {
		t.Fatalf("PlainText() = %q, want %q", got, want)
	}
}

func TestPlainTextOfEmptyTerminalIsEmpty(t *testing.T) {
	got, err := newMirror(t).PlainText()
	if err != nil || got != "" {
		t.Fatalf("PlainText() = %q, %v", got, err)
	}
}

func TestScrollbackFollowsTheRequestedLines(t *testing.T) {
	// The oldest page of rows goes at once, so slightly fewer lines than requested can remain.
	for limit, atLeast := range map[int]int{100: 100, 5000: 4500, 50000: 49500} {
		t.Run(strconv.Itoa(limit), func(t *testing.T) {
			m, err := New(cols, rows, limit)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			written := limit + 5000
			var output bytes.Buffer
			for i := range written {
				fmt.Fprintf(&output, "\x1b[38;5;%dmline %d\x1b[0m\r\n", i%256, i)
			}
			m.Write(output.Bytes())
			if n := must(m.term.ScrollbackRows()); n < atLeast || n > limit+500 {
				t.Fatalf("scrollback rows = %d, want between %d and %d", n, atLeast, limit+500)
			}
		})
	}
}

func TestGraphemeClustersOccupyTwoCells(t *testing.T) {
	for _, cluster := range []string{"👨‍👩‍👧‍👦", "🇯🇵", "👍🏽", "❤️", "漢"} {
		m := newMirror(t)
		m.Write([]byte("\x1bc" + cluster))
		if x := must(m.term.Cursor()).X; x != 2 {
			t.Errorf("%s moved the cursor to column %d, want 2", cluster, x)
		}
	}
}

func TestSnapshotReflowsAfterResize(t *testing.T) {
	stream := []byte(strings.Repeat("0123456789", 20) + "\r\nshort\r\n" + strings.Repeat("漢字", 50))
	orig := newMirror(t)
	orig.Write(stream)
	replay := newMirror(t)
	replay.Write(must(orig.Snapshot()))
	for _, width := range []int{120, 50, 80} {
		must(orig.Resize(width, rows))
		must(replay.Resize(width, rows))
		assertSameState(t, observe(orig), observe(replay))
	}
}

func TestSnapshotKeepsRowsApartWithoutAutowrap(t *testing.T) {
	assertRoundTrip(
		t,
		[]byte(strings.Repeat("x", 200)+"\x1b[?7l"+strings.Repeat("y", 200)+"\r\nend"),
	)
}

func TestSnapshotRestoresColors(t *testing.T) {
	orig := newMirror(t)
	orig.Write([]byte("\x1b]4;1;rgb:12/34/56;200;#abcdef\x07" +
		"\x1b]10;#010203\x07\x1b]11;#040506\x07\x1b]12;#070809\x07"))
	replay := newMirror(t)
	replay.Write(must(orig.Snapshot()))

	palette := must(replay.term.Palette())
	if got, want := palette[1], (ghostty.RGB{R: 0x12, G: 0x34, B: 0x56}); got != want {
		t.Errorf("palette[1] = %v, want %v", got, want)
	}
	if got, want := palette[200], (ghostty.RGB{R: 0xab, G: 0xcd, B: 0xef}); got != want {
		t.Errorf("palette[200] = %v, want %v", got, want)
	}
	colors := must(replay.term.Colors())
	for name, c := range map[string]struct {
		got  *ghostty.RGB
		want ghostty.RGB
	}{
		"foreground": {colors.Foreground, ghostty.RGB{R: 1, G: 2, B: 3}},
		"background": {colors.Background, ghostty.RGB{R: 4, G: 5, B: 6}},
		"cursor":     {colors.Cursor, ghostty.RGB{R: 7, G: 8, B: 9}},
	} {
		if c.got == nil || *c.got != c.want {
			t.Errorf("%s = %v, want %v", name, c.got, c.want)
		}
	}
}

func TestSnapshotLeavesDefaultColorsAlone(t *testing.T) {
	snap := must(newMirror(t).Snapshot())
	for _, osc := range []string{"\x1b]10;", "\x1b]11;", "\x1b]12;"} {
		if bytes.Contains(snap, []byte(osc)) {
			t.Errorf("snapshot sets a default color with %q", osc)
		}
	}
}

func TestSnapshotContinuesUnfinishedOutput(t *testing.T) {
	for name, c := range map[string]struct{ head, tail string }{
		"escape sequence":                 {"red \x1b[3", "1mtext"},
		"UTF-8 character":                 {"\xe6\xbc", "\xa2 text"},
		"title":                           {"\x1b]2;half", " title\x07"},
		"sequence on an alternate screen": {"primary\x1b[?1049halt \x1b[5;", "10Htext"},
	} {
		t.Run(name, func(t *testing.T) {
			orig := newMirror(t)
			orig.Write([]byte(c.head))
			snap, err := orig.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			replay := newMirror(t)
			replay.Write(snap)
			orig.Write([]byte(c.tail))
			replay.Write([]byte(c.tail))
			assertSameState(t, observe(orig), observe(replay))
		})
	}
}
