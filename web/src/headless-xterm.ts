import type { IBuffer } from "@xterm/xterm";
import type { TerminalConfig } from "./attach-client.ts";
import { THEME, XtermEngine } from "./xterm-engine.ts";

interface Color {
  css: string;
  rgba: number;
}

interface ColorSet {
  foreground: Color;
  background: Color;
  cursor: Color;
  ansi: Color[];
}

interface Core {
  _themeService: HeadlessTheme;
  coreService: {
    kittyKeyboard: { flags: number };
    decPrivateModes: { cursorStyle?: string; cursorBlink?: boolean };
  };
}

const SPECIAL_COLORS = ["foreground", "background", "cursor"] as const;
const PALETTE_SIZE = 256;
const ANSI_NAMES = [
  "black",
  "red",
  "green",
  "yellow",
  "blue",
  "magenta",
  "cyan",
  "white",
  "brightBlack",
  "brightRed",
  "brightGreen",
  "brightYellow",
  "brightBlue",
  "brightMagenta",
  "brightCyan",
  "brightWhite",
] as const satisfies readonly (keyof typeof THEME)[];

function color(css: string): Color {
  return { css, rgba: Number.parseInt(`${css.slice(1)}ff`, 16) };
}

function hex(...channels: number[]): string {
  return `#${channels.map((channel) => channel.toString(16).padStart(2, "0")).join("")}`;
}

function defaultPalette(): Color[] {
  const palette = ANSI_NAMES.map((name) => color(THEME[name]));
  const level = (step: number) => (step === 0 ? 0 : step * 40 + 55);
  for (let i = 0; i < 216; i++) {
    palette.push(color(hex(level(Math.floor(i / 36)), level(Math.floor(i / 6) % 6), level(i % 6))));
  }
  for (let i = 0; i < 24; i++) palette.push(color(hex(i * 10 + 8, i * 10 + 8, i * 10 + 8)));
  return palette;
}

const DEFAULT_COLORS: ColorSet = {
  foreground: color(THEME.foreground),
  background: color(THEME.background),
  cursor: color(THEME.cursor),
  ansi: defaultPalette(),
};

// xterm.js creates its color service in open(), which requires a DOM.
class HeadlessTheme {
  readonly colors = { ...DEFAULT_COLORS, ansi: [...DEFAULT_COLORS.ansi] };

  modifyColors(change: (colors: ColorSet) => void): void {
    change(this.colors);
  }

  restoreColor(index: number | undefined): void {
    if (index === undefined) {
      this.colors.ansi = [...DEFAULT_COLORS.ansi];
      return;
    }
    const special = SPECIAL_COLORS[index - PALETTE_SIZE];
    if (special) {
      this.colors[special] = DEFAULT_COLORS[special];
    } else {
      this.colors.ansi[index] = DEFAULT_COLORS.ansi[index] as Color;
    }
  }
}

export type Cell = [chars: string, width: number, style: string];

export interface ScreenState {
  lines: string[];
  wrapped: boolean[];
  cells: Cell[][];
}

export interface TerminalState {
  primary: ScreenState;
  alternate: ScreenState;
  onAlternateScreen: boolean;
  scrollbackRows: number;
  cursor: { x: number; y: number };
  cursorStyle: string;
  title: string;
  palette: string[];
  colors: { foreground: string; background: string; cursor: string };
  kittyKeyboardFlags: number;
  modes: Record<string, unknown>;
  input: string[];
}

function colorName(isPalette: boolean, isRgb: boolean, value: number): string {
  if (isPalette) return `palette ${value}`;
  return isRgb ? `rgb ${value}` : "default";
}

function screenState(buffer: IBuffer): ScreenState {
  const state: ScreenState = { lines: [], wrapped: [], cells: [] };
  const cellData = buffer.getNullCell();
  for (let y = 0; y < buffer.length; y++) {
    const line = buffer.getLine(y);
    if (!line) throw new Error(`no line ${y}`);
    state.lines.push(line.translateToString(true).trimEnd());
    state.wrapped.push(line.isWrapped);
    const row: Cell[] = [];
    for (let x = 0; x < line.length; x++) {
      const cell = line.getCell(x, cellData);
      if (!cell) throw new Error(`no cell ${x},${y}`);
      const style = [
        colorName(cell.isFgPalette(), cell.isFgRGB(), cell.getFgColor()),
        colorName(cell.isBgPalette(), cell.isBgRGB(), cell.getBgColor()),
        cell.isBold(),
        cell.isItalic(),
        cell.isDim(),
        cell.isUnderline(),
        cell.isBlink(),
        cell.isInverse(),
        cell.isInvisible(),
        cell.isStrikethrough(),
        cell.isOverline(),
      ].join();
      row.push([cell.getChars() || " ", cell.getWidth(), style]);
    }
    state.cells.push(row);
  }
  return state;
}

export class HeadlessXterm {
  readonly engine: XtermEngine;
  private readonly core: Core;
  private readonly input: string[] = [];
  private title = "";

  constructor(config: TerminalConfig) {
    this.engine = new XtermEngine(config);
    this.core = (this.engine.terminal as unknown as { _core: Core })._core;
    this.core._themeService = new HeadlessTheme();
    this.engine.terminal.onTitleChange((title) => {
      this.title = title;
    });
    this.engine.onInput((data) => this.input.push(typeof data === "string" ? data : new TextDecoder().decode(data)));
  }

  parsed(): Promise<void> {
    return new Promise((resolve) => this.engine.terminal.write("", resolve));
  }

  state(): TerminalState {
    const { buffer, modes } = this.engine.terminal;
    const { ansi, foreground, background, cursor } = this.core._themeService.colors;
    const { cursorStyle, cursorBlink } = this.core.coreService.decPrivateModes;
    return {
      primary: screenState(buffer.normal),
      alternate: screenState(buffer.alternate),
      onAlternateScreen: buffer.active.type === "alternate",
      scrollbackRows: buffer.active.baseY,
      cursor: { x: buffer.active.cursorX, y: buffer.active.cursorY },
      cursorStyle: `${cursorBlink ? "blinking" : "steady"} ${cursorStyle ?? "block"}`,
      title: this.title,
      palette: ansi.map(({ css }) => css),
      colors: { foreground: foreground.css, background: background.css, cursor: cursor.css },
      kittyKeyboardFlags: this.core.coreService.kittyKeyboard.flags,
      modes: { ...modes },
      input: [...this.input],
    };
  }
}
