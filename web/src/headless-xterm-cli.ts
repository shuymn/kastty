import type { TerminalConfig } from "./attach-client.ts";
import { HeadlessXterm } from "./headless-xterm.ts";

type Step = { write: string } | { reset: true } | { resize: [cols: number, rows: number] };

const { config, steps } = (await Bun.stdin.json()) as { config: TerminalConfig; steps: Step[] };
const xterm = new HeadlessXterm(config);
for (const step of steps) {
  if ("write" in step) {
    xterm.engine.write(Uint8Array.fromBase64(step.write));
  } else if ("resize" in step) {
    xterm.engine.terminal.resize(...step.resize);
  } else {
    xterm.engine.reset();
  }
}
await xterm.parsed();
await Bun.write(Bun.stdout, JSON.stringify(xterm.state()));
