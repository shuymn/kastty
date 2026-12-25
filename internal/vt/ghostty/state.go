package ghostty

// #include <ghostty/vt.h>
import "C"

import "unsafe"

type RGB struct{ R, G, B uint8 }

type Palette [256]RGB

type Colors struct{ Foreground, Background, Cursor *RGB }

type Cursor struct {
	X, Y    uint16
	Visible bool
}

func (t *Terminal) get(op string, data C.GhosttyTerminalData, out unsafe.Pointer) error {
	return check(op, C.ghostty_terminal_get(t.handle, data, out))
}

func (t *Terminal) Title() (string, error) {
	var title C.GhosttyString
	if err := t.get(
		"read title",
		C.GHOSTTY_TERMINAL_DATA_TITLE,
		unsafe.Pointer(&title),
	); err != nil {
		return "", err
	}
	return string(unsafe.Slice((*byte)(title.ptr), int(title.len))), nil
}

func (t *Terminal) OnAlternateScreen() (bool, error) {
	var screen C.GhosttyTerminalScreen
	err := t.get(
		"read active screen",
		C.GHOSTTY_TERMINAL_DATA_ACTIVE_SCREEN,
		unsafe.Pointer(&screen),
	)
	return screen == C.GHOSTTY_TERMINAL_SCREEN_ALTERNATE, err
}

func (t *Terminal) PrivateMode(mode uint16) (bool, error) {
	config := C.GhosttyTerminalModeConfig{mode: C.ghostty_mode_new(C.uint16_t(mode), false)}
	err := t.get("read mode", C.GHOSTTY_TERMINAL_DATA_MODE, unsafe.Pointer(&config))
	return bool(config.value), err
}

func (t *Terminal) Cursor() (Cursor, error) {
	var x, y C.uint16_t
	var visible C.bool
	if err := t.get(
		"read cursor column",
		C.GHOSTTY_TERMINAL_DATA_CURSOR_X,
		unsafe.Pointer(&x),
	); err != nil {
		return Cursor{}, err
	}
	if err := t.get(
		"read cursor row",
		C.GHOSTTY_TERMINAL_DATA_CURSOR_Y,
		unsafe.Pointer(&y),
	); err != nil {
		return Cursor{}, err
	}
	err := t.get(
		"read cursor visibility",
		C.GHOSTTY_TERMINAL_DATA_CURSOR_VISIBLE,
		unsafe.Pointer(&visible),
	)
	return Cursor{X: uint16(x), Y: uint16(y), Visible: bool(visible)}, err
}

func (t *Terminal) ScrollbackRows() (int, error) {
	var rows C.size_t
	err := t.get(
		"read scrollback rows",
		C.GHOSTTY_TERMINAL_DATA_SCROLLBACK_ROWS,
		unsafe.Pointer(&rows),
	)
	return int(rows), err
}

func (t *Terminal) KittyKeyboardFlags() (uint8, error) {
	var flags C.uint8_t
	err := t.get(
		"read keyboard flags",
		C.GHOSTTY_TERMINAL_DATA_KITTY_KEYBOARD_FLAGS,
		unsafe.Pointer(&flags),
	)
	return uint8(flags), err
}

func (t *Terminal) Palette() (Palette, error) {
	var colors [len(Palette{})]C.GhosttyColorRgb
	var palette Palette
	if err := t.get(
		"read palette",
		C.GHOSTTY_TERMINAL_DATA_COLOR_PALETTE,
		unsafe.Pointer(&colors),
	); err != nil {
		return palette, err
	}
	for i, c := range colors {
		palette[i] = rgb(c)
	}
	return palette, nil
}

func (t *Terminal) Colors() (Colors, error) {
	var colors Colors
	for _, c := range []struct {
		data C.GhosttyTerminalData
		out  **RGB
	}{
		{C.GHOSTTY_TERMINAL_DATA_COLOR_FOREGROUND, &colors.Foreground},
		{C.GHOSTTY_TERMINAL_DATA_COLOR_BACKGROUND, &colors.Background},
		{C.GHOSTTY_TERMINAL_DATA_COLOR_CURSOR, &colors.Cursor},
	} {
		var value C.GhosttyColorRgb
		result := C.ghostty_terminal_get(t.handle, c.data, unsafe.Pointer(&value))
		if result == C.GHOSTTY_NO_VALUE {
			continue
		}
		if err := check("read default color", result); err != nil {
			return Colors{}, err
		}
		override := rgb(value)
		*c.out = &override
	}
	return colors, nil
}

func rgb(c C.GhosttyColorRgb) RGB {
	return RGB{R: uint8(c.r), G: uint8(c.g), B: uint8(c.b)}
}

func (t *Terminal) CursorStyle() (int, error) {
	var state C.GhosttyRenderState
	if err := check("create render state", C.ghostty_render_state_new(nil, &state)); err != nil {
		return 0, err
	}
	defer C.ghostty_render_state_free(state)
	if err := check(
		"update render state",
		C.ghostty_render_state_update(state, t.handle),
	); err != nil {
		return 0, err
	}
	cursor := C.GhosttyRenderStateCursor{size: C.sizeof_GhosttyRenderStateCursor}
	if err := check("read render cursor", C.ghostty_render_state_get(
		state, C.GHOSTTY_RENDER_STATE_DATA_CURSOR, unsafe.Pointer(&cursor),
	)); err != nil {
		return 0, err
	}
	return decscusr(cursor.visual_style, bool(cursor.blinking)), nil
}

func decscusr(style C.GhosttyRenderStateCursorVisualStyle, blinking bool) int {
	const blinkingBlock, blinkingUnderline, blinkingBar = 1, 3, 5
	param := blinkingBlock
	switch style {
	case C.GHOSTTY_RENDER_STATE_CURSOR_VISUAL_STYLE_UNDERLINE:
		param = blinkingUnderline
	case C.GHOSTTY_RENDER_STATE_CURSOR_VISUAL_STYLE_BAR:
		param = blinkingBar
	}
	if blinking {
		return param
	}
	return param + 1
}
