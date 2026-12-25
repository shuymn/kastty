package vt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type viewScreen struct {
	Lines   []string  `json:"lines"`
	Wrapped []bool    `json:"wrapped"`
	Cells   [][][]any `json:"cells"`
}

type viewCursor struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type viewState struct {
	Primary           viewScreen        `json:"primary"`
	Alternate         viewScreen        `json:"alternate"`
	OnAlternateScreen bool              `json:"onAlternateScreen"`
	ScrollbackRows    int               `json:"scrollbackRows"`
	Cursor            viewCursor        `json:"cursor"`
	CursorStyle       string            `json:"cursorStyle"`
	Title             string            `json:"title"`
	Palette           []string          `json:"palette"`
	Colors            map[string]string `json:"colors"`
	KittyFlags        uint8             `json:"kittyKeyboardFlags"`
	Modes             map[string]any    `json:"modes"`
	Input             []string          `json:"input"`
}

type viewStep map[string]any

func viewWrite(p []byte) viewStep        { return viewStep{"write": p} }
func viewReset() viewStep                { return viewStep{"reset": true} }
func viewResize(cols, rows int) viewStep { return viewStep{"resize": []int{cols, rows}} }

// Go's test cache tracks files accessed by the test process, so stat the sources read by Bun.
func trackViewSources(t *testing.T) {
	t.Helper()
	sources, err := filepath.Glob(filepath.Join("..", "..", "web", "src", "*.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range append(sources, filepath.Join("..", "..", "bun.lock")) {
		if _, err := os.Stat(name); err != nil {
			t.Fatal(err)
		}
	}
}

func view(t *testing.T, steps ...viewStep) viewState {
	t.Helper()
	trackViewSources(t)
	request, err := json.Marshal(map[string]any{
		"config": map[string]any{
			"cols": cols, "rows": rows, "fontFamily": "", "scrollback": testScrollback,
		},
		"steps": steps,
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bun", filepath.Join("..", "..", "web", "src", "headless-xterm-cli.ts"))
	cmd.Stdin = bytes.NewReader(request)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("replay in xterm.js (run `bun install` first): %v\n%s", err, stderr.String())
	}
	var s viewState
	if err := json.Unmarshal(out, &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Input) != 0 {
		t.Errorf("the view sent %q to the host as input", s.Input)
	}
	return s
}

func assertSameView(t *testing.T, name string, want, got viewState) {
	t.Helper()
	w, g := reflect.ValueOf(want), reflect.ValueOf(got)
	for i := range w.NumField() {
		a, b := w.Field(i).Interface(), g.Field(i).Interface()
		if reflect.DeepEqual(a, b) {
			continue
		}
		field := w.Type().Field(i).Name
		wantScreen, ok := a.(viewScreen)
		gotScreen, isScreen := b.(viewScreen)
		if ok && isScreen {
			t.Errorf("%s: %s differs: %s", name, field, diffScreens(wantScreen, gotScreen))
			continue
		}
		t.Errorf("%s: %s = %v, want %v", name, field, b, a)
	}
}

func diffScreens(want, got viewScreen) string {
	if len(want.Lines) != len(got.Lines) {
		return fmt.Sprintf("%d rows, want %d", len(got.Lines), len(want.Lines))
	}
	for y := range want.Lines {
		if want.Lines[y] != got.Lines[y] || want.Wrapped[y] != got.Wrapped[y] {
			return fmt.Sprintf("row %d = %q (wrapped %v), want %q (wrapped %v)",
				y, got.Lines[y], got.Wrapped[y], want.Lines[y], want.Wrapped[y])
		}
		for x := range want.Cells[y] {
			if !reflect.DeepEqual(want.Cells[y][x], got.Cells[y][x]) {
				return fmt.Sprintf(
					"cell %d,%d = %v, want %v",
					x,
					y,
					got.Cells[y][x],
					want.Cells[y][x],
				)
			}
		}
	}
	return "nothing"
}

func assertViewMatchesHost(t *testing.T, m *Mirror, v viewState) {
	t.Helper()
	host := observe(m)
	screen := v.Primary
	if v.OnAlternateScreen {
		screen = v.Alternate
	}
	lines := screen.Lines
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if got := strings.Join(lines, "\n"); got != host.Text {
		t.Errorf("view text differs\nhost %q\nview %q", tail(host.Text), tail(got))
	}
	// xterm.js puts the cursor after the last column until the pending wrap happens.
	if min(v.Cursor.X, cols-1) != int(host.Cursor.X) || v.Cursor.Y != int(host.Cursor.Y) {
		t.Errorf("view cursor = %+v, host cursor = %+v", v.Cursor, host.Cursor)
	}
	if styles := []string{
		"blinking block",
		"steady block",
		"blinking underline",
		"steady underline",
		"blinking bar",
		"steady bar",
	}; v.CursorStyle != styles[host.CursorStyle-1] {
		t.Errorf(
			"view cursor style = %q, host cursor style = %q",
			v.CursorStyle,
			styles[host.CursorStyle-1],
		)
	}
	if v.OnAlternateScreen != host.Alternate {
		t.Errorf("view on alternate screen = %v, host = %v", v.OnAlternateScreen, host.Alternate)
	}
	if v.ScrollbackRows != host.ScrollbackRows {
		t.Errorf("view scrollback = %d rows, host = %d", v.ScrollbackRows, host.ScrollbackRows)
	}
	if v.Title != host.Title {
		t.Errorf("view title = %q, host title = %q", v.Title, host.Title)
	}
	if v.KittyFlags != host.KittyFlags {
		t.Errorf("view keyboard flags = %d, host = %d", v.KittyFlags, host.KittyFlags)
	}
	for i, c := range host.Palette {
		if want := fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B); v.Palette[i] != want {
			t.Errorf("view palette[%d] = %s, host = %s", i, v.Palette[i], want)
		}
	}
}

func tail(s string) string {
	const limit = 400
	return s[max(0, len(s)-limit):]
}

func assertEnginesAgree(t *testing.T, stream []byte) {
	t.Helper()
	host := newMirror(t)
	host.Write(stream)
	snapshot, err := host.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	stale := []byte(strings.Repeat("stale output\r\n", 100) +
		"\x1b]4;3;#ff0000\x07\x1b]11;#00ff00\x07\x1b[3 q\x1b[20h\x1b[?1049h\x1b[?1h\x1b[>3u\x1b[2;5r\x1b]2;stale")

	live := view(t, viewWrite(stream))
	assertViewMatchesHost(t, host, live)
	attached := view(t, viewWrite(snapshot))
	assertSameView(t, "attached view", live, attached)
	resynced := view(t, viewWrite(stale), viewReset(), viewWrite(snapshot))
	if host.Title() == "" {
		resynced.Title = ""
	}
	assertSameView(t, "resynced view", live, resynced)

	if !live.OnAlternateScreen {
		return
	}
	leave := []byte("\x1b[0 q\x1b[?1049l")
	host.Write(leave)
	live = view(t, viewWrite(stream), viewWrite(leave))
	assertViewMatchesHost(t, host, live)
	assertSameView(t, "attached view after leaving the alternate screen",
		live, view(t, viewWrite(snapshot), viewWrite(leave)))
}

func TestViewMatchesHost(t *testing.T) {
	queries := "\x1b[5n\x1b[6n\x1b[?6n\x1b[?996n\x1b[c\x1b[>c\x1b[=c\x1b[?2026$p\x1b[4$p\x1b[>q\x1b[14t\x1b[18t\x1b[?u" +
		"\x1b]4;1;?\x07\x1b]10;?\x07\x1b]11;?;?\x07\x1b]12;?\x07\x1bP$qm\x1b\\\x1bP$q q\x1b\\"
	var styled strings.Builder
	for i := range 1500 {
		fmt.Fprintf(
			&styled,
			"\x1b[38;5;%dm%04d \x1b[1;4;48;2;%d;%d;%dmstyled\x1b[0m 彁 日本語 \ue0b0 👨‍👩‍👧‍👦 🇯🇵 👍🏽 é\r\n",
			16+i%240,
			i,
			i%256,
			i*7%256,
			i*13%256,
		)
	}
	for name, stream := range map[string]string{
		"styled scrollback with wide text": styled.String(),
		"soft-wrapped lines": strings.Repeat("彁あいうえお", 40) + "\r\n" +
			strings.Repeat("x", 200) + "\r\n" + strings.Repeat("a", 79) + "漢字\r\nprompt$ ",
		"pending wrap": strings.Repeat("z", 80),
		"primary screen queries and modes": "$ " + queries +
			"\x1b[?1004h\x1b[?2004h\x1b[?1h\x1b[?1000h\x1b[?1006h\x1b[>1u\x1b[4 qdone",
		"colors, links and title": "\x1b]4;1;rgb:12/34/56;2;?;3;#abcdef\x07\x1b]10;#010203\x07\x1b]11;#040506\x07" +
			"\x1b]2;彁 — title\x07\x1b[31m\x1b]8;;https://example.com/a;b\x1b\\link\x1b]8;;\x1b\\ after",
		"full-screen program": styled.String()[:4000] + "\x1b[0m\r\n$ tui\r\n\x1b[?1049h\x1b[>1u\x1b[?1004h\x1b[?25l" +
			"\x1b[2J\x1b[H\x1b(0lqqqqk\x1b(B 彁 \uf015 👨‍👩‍👧‍👦\r\n\x1b[7mstatus\x1b[0m" + queries +
			"\x1b[3;20r\x1b[20;1H\x1b[44mbottom\r\n\x1b[Kscrolled\x1b[0m\x1b[r\x1b]2;tui\x07\x1b[6 q\x1b[12;34H",
		"alternate screen entered with a pen, line drawing and margins": "\x1b[1;31m\x1b(0\x1b[5;10r\x1b[?1049h\x1b[0m\x1b(B\x1b[r\x1b[H" +
			strings.Repeat("qqq\r\n", 22) + "plain",
		"unfinished sequence":                     "text \x1b[3",
		"unfinished sequence on alternate screen": "primary\x1b[?1049halt \x1b[3",
	} {
		t.Run(name, func(t *testing.T) { assertEnginesAgree(t, []byte(stream)) })
	}
}

func TestViewMatchesHostRecordedVim(t *testing.T) {
	file := filepath.Join(t.TempDir(), "text.txt")
	if err := os.WriteFile(
		file,
		[]byte(strings.Repeat("彁 日本語 \uf015 text\n", 60)),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	assertEnginesAgree(t, append([]byte("$ vim\r\n"), record(t,
		[]string{"10j", ":set nu\r", "ihello"},
		"vim", "-u", "NONE", "-N", "-c", "set mouse=a encoding=utf-8", file)...))
}

func TestViewMatchesHostAfterResize(t *testing.T) {
	stream := []byte(
		strings.Repeat(
			"0123456789",
			20,
		) + "\r\nshort\r\n" + strings.Repeat(
			"漢字",
			50,
		) + "\r\n$ \x1b[6n",
	)
	host := newMirror(t)
	host.Write(stream)
	snapshot := must(host.Snapshot())
	for _, width := range []int{120, 50} {
		must(host.Resize(width, rows))
		live := view(t, viewWrite(stream), viewResize(width, rows))
		assertViewMatchesHost(t, host, live)
		assertSameView(
			t,
			"attached view",
			live,
			view(t, viewWrite(snapshot), viewResize(width, rows)),
		)
		must(host.Resize(cols, rows))
	}
}
