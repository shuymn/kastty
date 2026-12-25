package ghostty

// #include <ghostty/vt.h>
import "C"

func (t *Terminal) FormatVT(unwrap bool) ([]byte, error) {
	return t.format(C.GhosttyFormatterTerminalOptions{
		emit:   C.GHOSTTY_FORMATTER_FORMAT_VT,
		unwrap: C.bool(unwrap),
		extra: C.GhosttyFormatterTerminalExtra{
			palette:          true,
			modes:            true,
			scrolling_region: true,
			tabstops:         true,
			keyboard:         true,
			screen: C.GhosttyFormatterScreenExtra{
				cursor:         true,
				style:          true,
				hyperlink:      true,
				kitty_keyboard: true,
				charsets:       true,
			},
		},
	})
}

func (t *Terminal) FormatPlain(unwrap bool) ([]byte, error) {
	return t.format(C.GhosttyFormatterTerminalOptions{
		emit:   C.GHOSTTY_FORMATTER_FORMAT_PLAIN,
		unwrap: C.bool(unwrap),
		trim:   true,
	})
}

func (t *Terminal) format(options C.GhosttyFormatterTerminalOptions) ([]byte, error) {
	options.size = C.sizeof_GhosttyFormatterTerminalOptions
	options.extra.size = C.sizeof_GhosttyFormatterTerminalExtra
	options.extra.screen.size = C.sizeof_GhosttyFormatterScreenExtra
	var formatter C.GhosttyFormatter
	if err := check(
		"create formatter",
		C.ghostty_formatter_terminal_new(nil, &formatter, t.handle, options),
	); err != nil {
		return nil, err
	}
	defer C.ghostty_formatter_free(formatter)
	var data *C.uint8_t
	var size C.size_t
	if err := check(
		"format terminal",
		C.ghostty_formatter_format_alloc(formatter, nil, &data, &size),
	); err != nil {
		return nil, err
	}
	defer C.ghostty_free(nil, data, size)
	return appendBytes(nil, data, size), nil
}

func (t *Terminal) AppendContinuation(dst []byte) ([]byte, error) {
	var data *C.uint8_t
	var size C.size_t
	if err := check(
		"read unfinished sequence",
		C.ghostty_terminal_continuation_alloc(t.handle, nil, &data, &size),
	); err != nil {
		return nil, err
	}
	defer C.ghostty_free(nil, data, size)
	return appendBytes(dst, data, size), nil
}
