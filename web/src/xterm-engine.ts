import { UnicodeGraphemesAddon } from "@xterm/addon-unicode-graphemes";
import {
  type IFunctionIdentifier,
  type ITerminalInitOnlyOptions,
  type ITerminalOptions,
  type ITheme,
  Terminal,
} from "@xterm/xterm";
import type { TerminalConfig, TerminalInput } from "./attach-client.ts";

export const DEFAULT_FONT_SIZE = 14;
export const DEFAULT_FONT_FAMILY = '"M PLUS 1 Code Variable", "Symbols Nerd Font Mono", monospace';

export const THEME = {
  background: "#282c34",
  foreground: "#ffffff",
  cursor: "#ffffff",
  black: "#1d1f21",
  red: "#cc6666",
  green: "#b5bd68",
  yellow: "#f0c674",
  blue: "#81a2be",
  magenta: "#b294bb",
  cyan: "#8abeb7",
  white: "#c5c8c6",
  brightBlack: "#666666",
  brightRed: "#d54e53",
  brightGreen: "#b9ca4a",
  brightYellow: "#e7c547",
  brightBlue: "#7aa6da",
  brightMagenta: "#c397d8",
  brightCyan: "#70c0b1",
  brightWhite: "#eaeaea",
} as const satisfies ITheme;

// Hidden tabs can hit xterm.js's 50 MB write limit before its timers run.
export const MAX_UNPARSED_BYTES = 16 << 20;

// CAN aborts partial sequences. In xterm.js, RIS keeps colors, cursor settings and LNM.
const FULL_RESET = new TextEncoder().encode(
  "\x18\x1bc\x1b]104\x07\x1b]110\x07\x1b]111\x07\x1b]112\x07\x1b[?12l\x1b[20l\x1b[0 q",
);

// xterm.js reports focus immediately while processing DECSET 1004.
const REPLYING_CSI: readonly IFunctionIdentifier[] = [
  { final: "c" },
  { prefix: ">", final: "c" },
  { prefix: "=", final: "c" },
  { final: "n" },
  { prefix: "?", final: "n" },
  { intermediates: "$", final: "p" },
  { prefix: "?", intermediates: "$", final: "p" },
  { prefix: ">", final: "q" },
  { final: "t" },
  { prefix: "?", final: "u" },
  { prefix: "?", final: "h" },
];
const REPLYING_OSC: readonly number[] = [4, 10, 11, 12];
const REPLYING_DCS: readonly IFunctionIdentifier[] = [{ intermediates: "$", final: "q" }];

// An unquoted CSS family name is invalid when a word starts with a digit.
export function quoteFontFamily(family: string): string {
  if (family.startsWith('"') || family.startsWith("'")) return family;
  return `"${family}"`;
}

export function terminalOptions(config: TerminalConfig): ITerminalOptions & ITerminalInitOnlyOptions {
  return {
    cols: config.cols,
    rows: config.rows,
    scrollback: config.scrollback,
    fontSize: DEFAULT_FONT_SIZE,
    fontFamily: quoteFontFamily(config.fontFamily || DEFAULT_FONT_FAMILY),
    theme: THEME,
    allowProposedApi: true,
    reflowCursorLine: true,
    rescaleOverlappingGlyphs: true,
    vtExtensions: { kittyKeyboard: true, colorSchemeQuery: false },
  };
}

interface WriteBufferInternals {
  _core: { _writeBuffer: { flushSyncAttempt(): void } };
}

export class XtermEngine {
  readonly terminal: Terminal;
  private unparsedBytes = 0;
  private replying = false;

  constructor(config: TerminalConfig) {
    this.terminal = new Terminal(terminalOptions(config));
    this.terminal.loadAddon(new UnicodeGraphemesAddon());
    this.terminal.unicode.activeVersion = "15-graphemes";
    this.detectReplies();
  }

  write(data: Uint8Array): void {
    this.unparsedBytes += data.length;
    this.terminal.write(data, () => {
      this.unparsedBytes -= data.length;
    });
    if (this.unparsedBytes > MAX_UNPARSED_BYTES) {
      (this.terminal as unknown as WriteBufferInternals)._core._writeBuffer.flushSyncAttempt();
    }
  }

  reset(): void {
    this.write(FULL_RESET);
  }

  onInput(listener: (data: TerminalInput) => void): void {
    this.terminal.onData((data) => {
      if (!this.replying) listener(data);
    });
    this.terminal.onBinary((data) => listener(Uint8Array.from(data, (char) => char.charCodeAt(0))));
  }

  private detectReplies(): void {
    // xterm.js emits its built-in replies synchronously between these handlers and onWriteParsed.
    this.terminal.onWriteParsed(() => {
      this.replying = false;
    });
    const expectReply = () => {
      this.replying = true;
      return false;
    };
    const { parser } = this.terminal;
    for (const id of REPLYING_CSI) parser.registerCsiHandler(id, expectReply);
    for (const id of REPLYING_OSC) parser.registerOscHandler(id, expectReply);
    for (const id of REPLYING_DCS) parser.registerDcsHandler(id, expectReply);
  }
}
