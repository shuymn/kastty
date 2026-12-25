import type { AttachSocket, TerminalConfig, TerminalInput, TerminalView } from "./attach-client.ts";
import type { Size } from "./protocol.ts";

const decoder = new TextDecoder();
const encoder = new TextEncoder();

export class FakeSocket implements AttachSocket {
  binaryType: BinaryType = "blob";
  readyState: number = WebSocket.OPEN;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;
  readonly sent: (string | Uint8Array)[] = [];
  closeRequested = false;

  constructor(
    readonly url: string,
    readonly protocols: string[],
  ) {}

  send(data: string | Uint8Array): void {
    this.sent.push(data);
  }

  close(): void {
    this.closeRequested = true;
  }

  get sentText(): string[] {
    return this.sent.filter((frame): frame is string => typeof frame === "string");
  }

  get sentInput(): string[] {
    return this.sent.filter((frame) => frame instanceof Uint8Array).map((frame) => decoder.decode(frame));
  }

  receiveText(message: unknown): void {
    this.onmessage?.({ data: typeof message === "string" ? message : JSON.stringify(message) } as MessageEvent);
  }

  receiveBinary(text: string): void {
    this.onmessage?.({ data: encoder.encode(text).buffer } as MessageEvent);
  }

  closeFromHost(): void {
    this.readyState = WebSocket.CLOSED;
    this.onclose?.({} as CloseEvent);
  }
}

export function socketFactory() {
  const sockets: FakeSocket[] = [];
  const createSocket = (url: string, protocols: string[]) => {
    const socket = new FakeSocket(url, protocols);
    sockets.push(socket);
    return socket;
  };
  return { sockets, createSocket };
}

export class FakeTerminal implements TerminalView {
  proposal: Size | undefined = { cols: 100, rows: 30 };
  focused = false;
  disposed = false;
  private inputListener: ((data: TerminalInput) => void) | null = null;
  private resizeListener: (() => void) | null = null;

  constructor(
    readonly config: TerminalConfig,
    readonly log: string[] = [],
  ) {
    this.log.push(`create ${config.cols}x${config.rows}`);
  }

  write(data: Uint8Array): void {
    this.log.push(`write ${decoder.decode(data)}`);
  }

  reset(): void {
    this.log.push("reset");
  }

  resize(cols: number, rows: number): void {
    this.log.push(`resize ${cols}x${rows}`);
  }

  focus(): void {
    this.focused = true;
  }

  proposeSize(): Size | undefined {
    return this.proposal;
  }

  onInput(listener: (data: TerminalInput) => void): void {
    this.inputListener = listener;
  }

  onContainerResize(listener: () => void): void {
    this.resizeListener = listener;
  }

  dispose(): void {
    this.disposed = true;
  }

  type(data: TerminalInput): void {
    this.inputListener?.(data);
  }

  containerResized(proposal: Size | undefined): void {
    this.proposal = proposal;
    this.resizeListener?.();
  }
}

export function attachedMessage(overrides: { id?: string; kind?: "main" | "editor"; title?: string } = {}) {
  return {
    t: "attached",
    session: { id: overrides.id ?? "main", kind: overrides.kind ?? "main" },
    size: { cols: 80, rows: 24 },
    title: overrides.title ?? "zsh",
    view: { fontFamily: "", scrollback: 50000 },
  };
}
