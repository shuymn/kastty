export const ALREADY_OPEN_MESSAGE = "An editor overlay is already open";

export interface OverlayClient {
  connect(): void;
  dispose(): void;
}

export interface EditorOverlayOptions {
  requestEditor(): void;
  createClient(id: string, onClosed: () => void): OverlayClient;
  setVisible(visible: boolean): void;
  showToast(message: string): void;
  onClosed(): void;
}

export type ShortcutEvent = Pick<KeyboardEvent, "ctrlKey" | "shiftKey" | "altKey" | "metaKey" | "code">;

export class EditorOverlay {
  private readonly options: EditorOverlayOptions;
  private client: OverlayClient | null = null;

  constructor(options: EditorOverlayOptions) {
    this.options = options;
  }

  isOpen(): boolean {
    return this.client !== null;
  }

  handleKeydown(event: ShortcutEvent): boolean {
    if (!(event.ctrlKey && event.shiftKey && !event.altKey && !event.metaKey && event.code === "KeyE")) return false;
    if (this.client) {
      this.options.showToast(ALREADY_OPEN_MESSAGE);
    } else {
      this.options.requestEditor();
    }
    return true;
  }

  open(id: string): void {
    if (this.client) return;
    this.options.setVisible(true);
    const client = this.options.createClient(id, () => this.close(client));
    this.client = client;
    client.connect();
  }

  private close(client: OverlayClient): void {
    if (this.client !== client) return;
    this.client = null;
    client.dispose();
    this.options.setVisible(false);
    this.options.onClosed();
  }
}
