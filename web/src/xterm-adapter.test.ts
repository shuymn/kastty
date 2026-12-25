import { afterEach, describe, expect, it, spyOn } from "bun:test";
import type { FitAddon } from "@xterm/addon-fit";
import type { WebglAddon } from "@xterm/addon-webgl";
import type { TerminalConfig } from "./attach-client.ts";
import { createXtermTerminal } from "./xterm-adapter.ts";
import { XtermEngine } from "./xterm-engine.ts";

const CONFIG: TerminalConfig = { cols: 80, rows: 24, fontFamily: "", scrollback: 1000 };
const CONTAINER = {} as HTMLElement;

class FakeResizeObserver {
  static instances: FakeResizeObserver[] = [];
  observed: unknown[] = [];
  disconnected = false;
  constructor(readonly callback: () => void) {
    FakeResizeObserver.instances.push(this);
  }
  observe(element: unknown): void {
    this.observed.push(element);
  }
  disconnect(): void {
    this.disconnected = true;
  }
}

const originalResizeObserver = globalThis.ResizeObserver;
afterEach(() => {
  globalThis.ResizeObserver = originalResizeObserver;
  FakeResizeObserver.instances = [];
});

function setup(options: { webglFails?: "create" | "activate"; proposal?: { cols: number; rows: number } } = {}) {
  const engine = new XtermEngine(CONFIG);
  const { terminal } = engine;
  const calls: string[] = [];
  spyOn(terminal, "open").mockImplementation((parent) => {
    expect(parent).toBe(CONTAINER);
    calls.push("open");
  });
  spyOn(terminal, "focus").mockImplementation(() => {
    calls.push("focus");
  });
  const clearTextureAtlas = spyOn(terminal, "clearTextureAtlas").mockImplementation(() => {});
  const resize = spyOn(terminal, "resize");
  const fit = {
    activate: () => calls.push("fit activated"),
    dispose: () => {},
    fit: () => calls.push("fit"),
    proposeDimensions: () => ("proposal" in options ? options.proposal : { cols: 132, rows: 43 }),
  };
  let loseContext = () => {};
  const webgl = {
    activate: () => {
      calls.push("webgl activated");
      if (options.webglFails === "activate") throw new Error("WebGL2 not supported");
    },
    dispose: () => calls.push("webgl disposed"),
    onContextLoss: (listener: () => void) => {
      loseContext = listener;
    },
  };
  const fonts = new EventTarget();
  const view = createXtermTerminal(CONTAINER, CONFIG, {
    createEngine: () => engine,
    createFitAddon: () => fit as unknown as FitAddon,
    createWebglAddon: () => {
      if (options.webglFails === "create") throw new Error("Safari 16 is required");
      return webgl as unknown as WebglAddon;
    },
    fonts: () => fonts,
  });
  return { view, terminal, calls, clearTextureAtlas, resize, fonts, loseContext: () => loseContext() };
}

describe("createXtermTerminal", () => {
  it("enables WebGL once the terminal is open and takes the focus", () => {
    expect(setup().calls).toEqual(["fit activated", "open", "webgl activated", "focus"]);
  });

  it("goes back to the DOM renderer when the WebGL context is lost", () => {
    const { calls, loseContext } = setup();

    loseContext();

    expect(calls.at(-1)).toBe("webgl disposed");
  });

  it.each(["create", "activate"] as const)("keeps working when WebGL fails to %s", async (webglFails) => {
    const warn = spyOn(console, "warn").mockImplementation(() => {});
    const { view, terminal } = setup({ webglFails });
    expect(warn).toHaveBeenCalledTimes(1);
    warn.mockRestore();

    view.write(new TextEncoder().encode("text"));
    await new Promise<void>((resolve) => terminal.write("", resolve));

    expect(terminal.buffer.active.getLine(0)?.translateToString(true)).toBe("text");
  });

  it("proposes the container size without applying it", () => {
    const { view, calls, resize } = setup();

    expect(view.proposeSize()).toEqual({ cols: 132, rows: 43 });
    expect(resize).not.toHaveBeenCalled();
    expect(calls).not.toContain("fit");
  });

  it.each([
    ["is not laid out", undefined],
    ["has no computed size", { cols: Number.NaN, rows: Number.NaN }],
  ])("proposes nothing while the container %s", (_name, proposal) => {
    expect(setup({ proposal }).view.proposeSize()).toBeUndefined();
  });

  it("applies the host's size", () => {
    const { view, terminal } = setup();

    view.resize(100, 30);

    expect([terminal.cols, terminal.rows]).toEqual([100, 30]);
  });

  it("redraws glyphs when a font finishes loading, until it is disposed", () => {
    const { view, fonts, clearTextureAtlas } = setup();
    expect(clearTextureAtlas).not.toHaveBeenCalled();

    fonts.dispatchEvent(new Event("loadingdone"));
    expect(clearTextureAtlas).toHaveBeenCalledTimes(1);

    view.dispose();
    fonts.dispatchEvent(new Event("loadingdone"));
    expect(clearTextureAtlas).toHaveBeenCalledTimes(1);
  });

  it("reports container resizes once they settle, until it is disposed", async () => {
    globalThis.ResizeObserver = FakeResizeObserver as unknown as typeof ResizeObserver;
    const { view } = setup();
    let reports = 0;
    view.onContainerResize(() => reports++);
    const [observer] = FakeResizeObserver.instances;
    if (!observer) throw new Error("no observer");
    expect(observer.observed).toEqual([CONTAINER]);

    observer.callback();
    observer.callback();
    await Bun.sleep(150);
    expect(reports).toBe(1);

    observer.callback();
    view.dispose();
    await Bun.sleep(150);
    expect(reports).toBe(1);
    expect(observer.disconnected).toBe(true);
  });
});
