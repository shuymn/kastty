import {
  AUTH_SUBPROTOCOL_PREFIX,
  encodeViewMessage,
  type HostMessage,
  ProtocolError,
  parseHostMessage,
  type Size,
  SUBPROTOCOL,
  type ViewConfig,
  type ViewMessage,
} from "./protocol.ts";

export type ConnectionState = "connecting" | "connected" | "disconnected";

export type TerminalConfig = Size & ViewConfig;

export type TerminalInput = string | Uint8Array<ArrayBuffer>;

export interface TerminalView {
  write(data: Uint8Array): void;
  reset(): void;
  resize(cols: number, rows: number): void;
  focus(): void;
  proposeSize(): Size | undefined;
  onInput(listener: (data: TerminalInput) => void): void;
  onContainerResize(listener: () => void): void;
  dispose(): void;
}

export interface AttachSocket {
  binaryType: BinaryType;
  readonly readyState: number;
  onmessage: ((event: MessageEvent) => void) | null;
  onclose: ((event: CloseEvent) => void) | null;
  send(data: string | Uint8Array<ArrayBuffer>): void;
  close(): void;
}

export interface AttachClientOptions {
  url: string;
  token: string;
  createTerminal(config: TerminalConfig): TerminalView;
  createSocket?: (url: string, protocols: string[]) => AttachSocket;
  canSendInput?: () => boolean;
  onStateChange?: (state: ConnectionState) => void;
  onTitle?: (title: string) => void;
  onError?: (message: string) => void;
  onEditor?: (id: string) => void;
  onExit?: (code: number) => void;
}

export const MAX_INPUT_FRAME_BYTES = 1 << 20;

export function splitInput(bytes: Uint8Array<ArrayBuffer>, max = MAX_INPUT_FRAME_BYTES): Uint8Array<ArrayBuffer>[] {
  const frames: Uint8Array<ArrayBuffer>[] = [];
  let start = 0;
  while (start < bytes.length) {
    let end = Math.min(start + max, bytes.length);
    while (end < bytes.length && end > start + 1 && ((bytes[end] ?? 0) & 0xc0) === 0x80) end--;
    frames.push(bytes.subarray(start, end));
    start = end;
  }
  return frames;
}

function defaultCreateSocket(url: string, protocols: string[]): AttachSocket {
  return new WebSocket(url, protocols);
}

export class AttachClient {
  private readonly options: AttachClientOptions;
  private readonly encoder = new TextEncoder();
  private socket: AttachSocket | null = null;
  private terminal: TerminalView | null = null;
  private state: ConnectionState = "disconnected";
  private started = false;
  private reportedSize: Size | null = null;

  constructor(options: AttachClientOptions) {
    this.options = options;
  }

  connect(): void {
    if (this.started) return;
    this.started = true;
    this.setState("connecting");

    let socket: AttachSocket;
    try {
      const createSocket = this.options.createSocket ?? defaultCreateSocket;
      socket = createSocket(this.options.url, [SUBPROTOCOL, `${AUTH_SUBPROTOCOL_PREFIX}${this.options.token}`]);
    } catch (error) {
      this.options.onError?.(`Failed to connect: ${String(error)}`);
      this.setState("disconnected");
      return;
    }

    socket.binaryType = "arraybuffer";
    socket.onmessage = (event) => this.handleFrame(event.data);
    socket.onclose = () => {
      this.socket = null;
      this.setState("disconnected");
    };
    this.socket = socket;
  }

  requestEditor(): void {
    if (this.state === "connected") this.send({ t: "open-editor" });
  }

  focus(): void {
    this.terminal?.focus();
  }

  dispose(): void {
    this.closeSocket();
    this.terminal?.dispose();
    this.terminal = null;
  }

  private handleFrame(data: unknown): void {
    if (data instanceof ArrayBuffer) {
      this.requireTerminal("terminal data")?.write(new Uint8Array(data));
      return;
    }
    if (typeof data !== "string") return;

    let message: HostMessage;
    try {
      message = parseHostMessage(data);
    } catch (error) {
      if (!(error instanceof ProtocolError)) throw error;
      this.fail(error.message);
      return;
    }
    this.handleMessage(message);
  }

  private handleMessage(message: HostMessage): void {
    switch (message.t) {
      case "attached": {
        if (this.terminal) {
          this.fail("attached received twice");
          return;
        }
        const terminal = this.options.createTerminal({ ...message.size, ...message.view });
        this.terminal = terminal;
        terminal.onInput((data) => this.sendInput(data));
        terminal.onContainerResize(() => this.reportSize());
        this.options.onTitle?.(message.title);
        this.setState("connected");
        this.reportSize();
        return;
      }
      case "snapshot":
        this.requireTerminal(message.t)?.reset();
        return;
      case "size":
        this.requireTerminal(message.t)?.resize(message.cols, message.rows);
        return;
      case "title":
        this.options.onTitle?.(message.title);
        return;
      case "editor":
        this.options.onEditor?.(message.id);
        return;
      case "error":
        this.options.onError?.(message.message);
        return;
      case "exit":
        this.options.onExit?.(message.code);
        return;
    }
  }

  private sendInput(data: TerminalInput): void {
    if (this.state !== "connected") return;
    if (this.options.canSendInput && !this.options.canSendInput()) return;
    const bytes = typeof data === "string" ? this.encoder.encode(data) : data;
    for (const frame of splitInput(bytes)) this.send(frame);
  }

  private reportSize(): void {
    if (this.state !== "connected") return;
    const size = this.terminal?.proposeSize();
    if (!size) return;
    if (this.reportedSize && this.reportedSize.cols === size.cols && this.reportedSize.rows === size.rows) return;
    this.reportedSize = size;
    this.send({ t: "resize", cols: size.cols, rows: size.rows });
  }

  private requireTerminal(what: string): TerminalView | null {
    if (!this.terminal) this.fail(`${what} before attached`);
    return this.terminal;
  }

  private fail(reason: string): void {
    this.options.onError?.(`Protocol error: ${reason}`);
    this.closeSocket();
  }

  private closeSocket(): void {
    if (!this.socket) return;
    this.socket.onmessage = null;
    this.socket.close();
  }

  private send(data: ViewMessage | Uint8Array<ArrayBuffer>): void {
    if (this.socket?.readyState !== WebSocket.OPEN) return;
    this.socket.send(data instanceof Uint8Array ? data : encodeViewMessage(data));
  }

  private setState(state: ConnectionState): void {
    if (this.state === state) return;
    this.state = state;
    this.options.onStateChange?.(state);
  }
}
