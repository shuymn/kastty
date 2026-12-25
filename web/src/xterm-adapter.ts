import { FitAddon } from "@xterm/addon-fit";
import { WebglAddon } from "@xterm/addon-webgl";
import type { Terminal } from "@xterm/xterm";
import type { TerminalConfig, TerminalView } from "./attach-client.ts";
import type { Size } from "./protocol.ts";
import { XtermEngine } from "./xterm-engine.ts";

const RESIZE_DEBOUNCE_MS = 100;

export interface XtermParts {
  createEngine(config: TerminalConfig): XtermEngine;
  createFitAddon(): FitAddon;
  createWebglAddon(): WebglAddon;
  fonts(): EventTarget | undefined;
}

const browserParts: XtermParts = {
  createEngine: (config) => new XtermEngine(config),
  createFitAddon: () => new FitAddon(),
  createWebglAddon: () => new WebglAddon(),
  fonts: () => document.fonts,
};

function enableWebgl(terminal: Terminal, createAddon: () => WebglAddon): void {
  let webgl: WebglAddon | undefined;
  try {
    const addon = createAddon();
    webgl = addon;
    addon.onContextLoss(() => addon.dispose());
    terminal.loadAddon(addon);
  } catch (error) {
    console.warn("WebGL2 is unavailable; using the DOM renderer", error);
    webgl?.dispose();
  }
}

function proposeSize(fit: FitAddon): Size | undefined {
  const size = fit.proposeDimensions();
  if (!size || !Number.isFinite(size.cols) || !Number.isFinite(size.rows)) return undefined;
  return size;
}

export function createXtermTerminal(
  container: HTMLElement,
  config: TerminalConfig,
  parts: XtermParts = browserParts,
): TerminalView {
  const engine = parts.createEngine(config);
  const { terminal } = engine;
  const fit = parts.createFitAddon();
  terminal.loadAddon(fit);
  terminal.open(container);
  enableWebgl(terminal, () => parts.createWebglAddon());
  terminal.focus();

  const fonts = parts.fonts();
  const redrawGlyphs = () => terminal.clearTextureAtlas();
  fonts?.addEventListener("loadingdone", redrawGlyphs);

  let observer: ResizeObserver | undefined;
  let debounceTimer: ReturnType<typeof setTimeout> | undefined;

  return {
    write: (data) => engine.write(data),
    reset: () => engine.reset(),
    resize: (cols, rows) => terminal.resize(cols, rows),
    focus: () => terminal.focus(),
    proposeSize: () => proposeSize(fit),
    onInput: (listener) => engine.onInput(listener),
    onContainerResize(listener) {
      observer?.disconnect();
      observer = new ResizeObserver(() => {
        clearTimeout(debounceTimer);
        debounceTimer = setTimeout(listener, RESIZE_DEBOUNCE_MS);
      });
      observer.observe(container);
    },
    dispose() {
      observer?.disconnect();
      clearTimeout(debounceTimer);
      fonts?.removeEventListener("loadingdone", redrawGlyphs);
      terminal.dispose();
    },
  };
}
