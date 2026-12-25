import { describe, expect, it, spyOn } from "bun:test";
import type { TerminalConfig } from "./attach-client.ts";
import { HeadlessXterm } from "./headless-xterm.ts";
import { DEFAULT_FONT_FAMILY, MAX_UNPARSED_BYTES, quoteFontFamily, THEME, terminalOptions } from "./xterm-engine.ts";

const CONFIG: TerminalConfig = { cols: 80, rows: 24, fontFamily: "", scrollback: 50000 };
const encode = (text: string) => new TextEncoder().encode(text);

function setup() {
  const xterm = new HeadlessXterm(CONFIG);
  const { engine } = xterm;
  const emitted: string[] = [];
  engine.terminal.onData((text) => emitted.push(text));
  return {
    xterm,
    engine,
    terminal: engine.terminal,
    write: (text: string) => engine.write(encode(text)),
    emitted,
  };
}

describe("terminalOptions", () => {
  it("passes the host's size and scrollback lines through", () => {
    expect(terminalOptions(CONFIG)).toEqual({
      cols: 80,
      rows: 24,
      scrollback: 50000,
      fontSize: 14,
      fontFamily: DEFAULT_FONT_FAMILY,
      theme: THEME,
      allowProposedApi: true,
      reflowCursorLine: true,
      rescaleOverlappingGlyphs: true,
      vtExtensions: { kittyKeyboard: true, colorSchemeQuery: false },
    });
  });

  it("quotes a configured font family", () => {
    expect(terminalOptions({ ...CONFIG, fontFamily: "UDEV Gothic 35NF" }).fontFamily).toBe('"UDEV Gothic 35NF"');
  });
});

describe("quoteFontFamily", () => {
  it("keeps an already quoted name or list", () => {
    expect(quoteFontFamily('"Fira Code"')).toBe('"Fira Code"');
    expect(quoteFontFamily("'Fira Code'")).toBe("'Fira Code'");
    expect(quoteFontFamily(DEFAULT_FONT_FAMILY)).toBe(DEFAULT_FONT_FAMILY);
  });
});

describe("query replies", () => {
  it.each([
    ["DA1", "\x1b[c"],
    ["DA2", "\x1b[>c"],
    ["DSR status", "\x1b[5n"],
    ["DSR cursor position", "\x1b[6n"],
    ["DECDSR cursor position", "\x1b[?6n"],
    ["DECRQM ANSI", "\x1b[4$p"],
    ["DECRQM private", "\x1b[?2026$p"],
    ["XTVERSION", "\x1b[>q"],
    ["Kitty keyboard flags", "\x1b[?u"],
    ["palette color", "\x1b]4;1;?\x07"],
    ["foreground", "\x1b]10;?\x07"],
    ["background", "\x1b]11;?\x1b\\"],
    ["cursor color", "\x1b]12;?\x07"],
    ["all default colors", "\x1b]10;?;?;?\x07"],
    ["DECRQSS SGR", "\x1bP$qm\x1b\\"],
    ["DECRQSS invalid", "\x1bP$qx\x1b\\"],
    ["focus on DECSET 1004", "\x1b[?1004h"],
    ["focus among other modes", "\x1b[?2004;1004;1006h"],
  ])("never reach the host as input: %s", async (_name, query) => {
    const { xterm, write, emitted } = setup();

    write(`before${query}after`);
    await xterm.parsed();

    expect(emitted.length).toBeGreaterThan(0);
    expect(xterm.state().input).toEqual([]);
    expect(xterm.state().primary.lines[0]).toBe("beforeafter");
  });

  it.each([
    ["DA3", "\x1b[=c"],
    ["color scheme", "\x1b[?996n"],
    ["window size in pixels", "\x1b[14t"],
    ["cell size", "\x1b[16t"],
    ["window size in cells", "\x1b[18t"],
    ["title", "\x1b[21t"],
  ])("are not made at all: %s", async (_name, query) => {
    const { xterm, write, emitted } = setup();

    write(query);
    await xterm.parsed();

    expect(emitted).toEqual([]);
  });

  it("stay suppressed when window reports are enabled", async () => {
    const { xterm, write, emitted, terminal } = setup();
    terminal.options.windowOptions = { getWinSizeChars: true };

    write("\x1b[18t");
    await xterm.parsed();

    expect(emitted).toEqual(["\x1b[8;24;80t"]);
    expect(xterm.state().input).toEqual([]);
  });

  it("do not hide input typed while queries wait for the parser", async () => {
    const { xterm, write, terminal } = setup();

    write("\x1b[6n\x1b[?1004h");
    terminal.input("a");
    await xterm.parsed();
    terminal.input("b");
    write("\x1b[c");
    terminal.input("\x1b[I");
    await xterm.parsed();

    expect(xterm.state().input).toEqual(["a", "b", "\x1b[I"]);
  });

  it("are suppressed when a resize parses the queue at once", () => {
    const { xterm, write, terminal, emitted } = setup();

    write("\x1b[6n");
    terminal.resize(100, 30);

    expect(emitted).toEqual(["\x1b[1;1R"]);
    expect(xterm.state().input).toEqual([]);

    terminal.input("after resize");
    expect(xterm.state().input).toEqual(["after resize"]);
  });

  it("leave the other effects of the same sequence in place", async () => {
    const { xterm, write } = setup();

    write("\x1b]4;1;?;2;rgb:12/34/56\x07\x1b]10;#010203;?;#070809\x07\x1b[?1004;2004h");
    await xterm.parsed();

    const { palette, colors, modes, input } = xterm.state();
    expect(palette[2]).toBe("#123456");
    expect(colors).toEqual({ foreground: "#010203", background: THEME.background, cursor: "#070809" });
    expect(modes).toMatchObject({ sendFocusMode: true, bracketedPasteMode: true });
    expect(input).toEqual([]);
  });
});

describe("input", () => {
  it("passes binary mouse reports through as raw bytes", () => {
    const { engine, terminal } = setup();
    const received: unknown[] = [];
    engine.onInput((data) => received.push(data));

    const core = (terminal as unknown as { _core: { coreService: { triggerBinaryEvent(data: string): void } } })._core;
    core.coreService.triggerBinaryEvent("\x1b[M \xff\x80");

    expect(received).toEqual([Uint8Array.of(0x1b, 0x5b, 0x4d, 0x20, 0xff, 0x80)]);
  });
});

describe("reset", () => {
  it("clears everything RIS leaves behind", async () => {
    const { xterm, engine, write, terminal } = setup();
    const fresh = xterm.state();

    write("\x1b]4;1;#123456\x07\x1b]10;#010203\x07\x1b]11;#040506\x07\x1b]12;#070809\x07");
    write("\x1b[?12h\x1b[20h\x1b[5 q\x1b[>1u\x1b[?1049h\x1b[?1;1004;2004h\x1b[3;5rtext");
    engine.reset();
    await xterm.parsed();

    expect(xterm.state()).toEqual(fresh);
    expect(terminal.options.convertEol).toBe(false);
    expect(terminal.options.cursorBlink).toBe(false);
  });

  it.each([
    ["text", "stale\r\n".repeat(100)],
    ["an unfinished escape sequence", "stale\x1b[3"],
    ["an unfinished string", "stale\x1b]2;title"],
    ["an unfinished character", "stale\u6f22"],
  ])("keeps output queued before it off the new screen: %s", async (name, stale) => {
    const { xterm, engine, write } = setup();
    const bytes = encode(stale);

    engine.write(name === "an unfinished character" ? bytes.subarray(0, -1) : bytes);
    engine.reset();
    write("snapshot");
    await xterm.parsed();

    const { primary, scrollbackRows, title } = xterm.state();
    expect(primary.lines.join("\n").trimEnd()).toBe("snapshot");
    expect(scrollbackRows).toBe(0);
    expect(title).toBe("");
  });
});

describe("write", () => {
  const FRAME = new Uint8Array(1 << 20).fill("x".charCodeAt(0));

  it("parses at once when too much output waits for throttled timers", () => {
    const { xterm, engine, terminal } = setup();
    const parsed = spyOn(
      (terminal as unknown as { _core: { _inputHandler: { parse(): void } } })._core._inputHandler,
      "parse",
    );

    for (let sent = 0; sent < MAX_UNPARSED_BYTES; sent += FRAME.length) engine.write(FRAME);
    expect(parsed).not.toHaveBeenCalled();

    engine.write(encode("\r\nlast"));
    expect(xterm.state().primary.lines.filter(Boolean).at(-1)).toBe("last");
  });

  it("never reaches the point where xterm.js discards output", async () => {
    const { xterm, engine } = setup();

    for (let sent = 0; sent < 80 << 20; sent += FRAME.length) engine.write(FRAME);
    engine.write(encode("\r\nlast"));
    await xterm.parsed();

    expect(xterm.state().primary.lines.filter(Boolean).at(-1)).toBe("last");
  });
});
