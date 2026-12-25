package ghostty

/*
#cgo CFLAGS: -DGHOSTTY_STATIC
#include <stdlib.h>
#include <string.h>
#include <ghostty/vt.h>

typedef struct {
	uint8_t *replies;
	size_t len;
	size_t cap;
	bool title_changed;
} kastty_effects;

static void kastty_write_pty(GhosttyTerminal terminal, void *userdata, const uint8_t *data, size_t len) {
	kastty_effects *effects = userdata;
	if (len > effects->cap - effects->len) {
		size_t cap = (effects->len + len) * 2;
		uint8_t *grown = realloc(effects->replies, cap);
		if (grown == NULL) abort();
		effects->replies = grown;
		effects->cap = cap;
	}
	memcpy(effects->replies + effects->len, data, len);
	effects->len += len;
}

static void kastty_title_changed(GhosttyTerminal terminal, void *userdata) {
	((kastty_effects *)userdata)->title_changed = true;
}

static GhosttyResult kastty_attach_effects(GhosttyTerminal terminal, kastty_effects *effects) {
	GhosttyResult result = ghostty_terminal_set(terminal, GHOSTTY_TERMINAL_OPT_USERDATA, effects);
	if (result != GHOSTTY_SUCCESS) return result;
	result = ghostty_terminal_set(terminal, GHOSTTY_TERMINAL_OPT_WRITE_PTY, (const void *)kastty_write_pty);
	if (result != GHOSTTY_SUCCESS) return result;
	return ghostty_terminal_set(terminal, GHOSTTY_TERMINAL_OPT_TITLE_CHANGED, (const void *)kastty_title_changed);
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

const (
	ModeWraparound      = 7
	ModeGraphemeCluster = 2027
)

// The libghostty-vt snapshot decoder has a 65 MiB continuation limit.
const maxContinuationBytes = 64 << 20

type resultError struct {
	op   string
	code int
}

func (e resultError) Error() string {
	return fmt.Sprintf("libghostty-vt: %s failed (result %d)", e.op, e.code)
}

func check(op string, result C.GhosttyResult) error {
	if result == C.GHOSTTY_SUCCESS {
		return nil
	}
	return resultError{op: op, code: int(result)}
}

type Size struct {
	Cols, Rows            uint16
	CellWidth, CellHeight uint32
}

type Terminal struct {
	handle  C.GhosttyTerminal
	effects *C.kastty_effects
}

func New(size Size, scrollbackLines uint) (*Terminal, error) {
	t := &Terminal{}
	if err := check(
		"create terminal",
		C.ghostty_terminal_new(nil, &t.handle, C.uint16_t(size.Cols), C.uint16_t(size.Rows)),
	); err != nil {
		return nil, err
	}
	if err := t.configure(size, scrollbackLines); err != nil {
		t.Close()
		return nil, err
	}
	return t, nil
}

func (t *Terminal) Close() {
	C.ghostty_terminal_free(t.handle)
	t.handle = nil
	if t.effects != nil {
		C.free(unsafe.Pointer(t.effects.replies))
		C.free(unsafe.Pointer(t.effects))
		t.effects = nil
	}
}

func (t *Terminal) Write(p []byte) ([]byte, bool) {
	if len(p) > 0 {
		C.ghostty_terminal_vt_write(t.handle, (*C.uint8_t)(unsafe.SliceData(p)), C.size_t(len(p)))
	}
	return t.drain()
}

func (t *Terminal) Resize(size Size) ([]byte, error) {
	err := check("resize terminal", C.ghostty_terminal_resize(
		t.handle,
		C.uint16_t(size.Cols),
		C.uint16_t(size.Rows),
		C.uint32_t(size.CellWidth),
		C.uint32_t(size.CellHeight),
	))
	replies, _ := t.drain()
	if err != nil {
		return nil, err
	}
	return replies, nil
}

func (t *Terminal) Clone() (*Terminal, error) {
	var data *C.uint8_t
	var size C.size_t
	if err := check(
		"encode snapshot",
		C.ghostty_snapshot_encode_alloc(t.handle, nil, &data, &size),
	); err != nil {
		return nil, err
	}
	defer C.ghostty_free(nil, data, size)
	var decoder C.GhosttySnapshotDecoder
	if err := check(
		"create snapshot decoder",
		C.ghostty_snapshot_decoder_new_buf(nil, &decoder, data, size),
	); err != nil {
		return nil, err
	}
	defer C.ghostty_snapshot_decoder_free(decoder)
	clone := &Terminal{}
	if err := check(
		"decode snapshot",
		C.ghostty_snapshot_decoder_decode(decoder, &clone.handle),
	); err != nil {
		return nil, err
	}
	return clone, nil
}

func (t *Terminal) configure(size Size, scrollbackLines uint) error {
	t.effects = (*C.kastty_effects)(C.calloc(1, C.sizeof_kastty_effects))
	if err := check("set callbacks", C.kastty_attach_effects(t.handle, t.effects)); err != nil {
		return err
	}
	if err := t.set(
		"clear scrollback byte limit",
		C.GHOSTTY_TERMINAL_OPT_SCROLLBACK_MAX_BYTES,
		nil,
	); err != nil {
		return err
	}
	lines := C.size_t(scrollbackLines)
	if err := t.set(
		"set scrollback lines",
		C.GHOSTTY_TERMINAL_OPT_SCROLLBACK_MAX_LINES,
		unsafe.Pointer(&lines),
	); err != nil {
		return err
	}
	continuation := C.size_t(maxContinuationBytes)
	if err := t.set(
		"track unfinished sequences",
		C.GHOSTTY_TERMINAL_OPT_CONTINUATION_MAX_BYTES,
		unsafe.Pointer(&continuation),
	); err != nil {
		return err
	}
	graphemes := C.GhosttyTerminalModeConfig{
		mode:  C.ghostty_mode_new(ModeGraphemeCluster, false),
		value: true,
	}
	if err := t.set(
		"enable grapheme clustering",
		C.GHOSTTY_TERMINAL_OPT_MODE_DEFAULT,
		unsafe.Pointer(&graphemes),
	); err != nil {
		return err
	}
	_, err := t.Resize(size)
	return err
}

func (t *Terminal) set(op string, option C.GhosttyTerminalOption, value unsafe.Pointer) error {
	return check(op, C.ghostty_terminal_set(t.handle, option, value))
}

func (t *Terminal) drain() ([]byte, bool) {
	if t.effects == nil {
		return nil, false
	}
	var replies []byte
	if t.effects.len > 0 {
		replies = appendBytes(nil, t.effects.replies, t.effects.len)
	}
	titleChanged := bool(t.effects.title_changed)
	t.effects.len = 0
	t.effects.title_changed = false
	return replies, titleChanged
}

func appendBytes(dst []byte, data *C.uint8_t, size C.size_t) []byte {
	return append(dst, unsafe.Slice((*byte)(data), int(size))...)
}
