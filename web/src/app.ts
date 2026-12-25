import {
  AttachClient,
  type AttachClientOptions,
  type ConnectionState,
  type TerminalConfig,
  type TerminalView,
} from "./attach-client.ts";
import { EditorOverlay, type ShortcutEvent } from "./editor-overlay.ts";
import { formatTabTitle } from "./tab-title.ts";

export const MAIN_SESSION_ID = "main";

const EXIT_NOT_EXECUTABLE = 126;
const EXIT_NOT_FOUND = 127;

export interface AppEnvironment {
  token: string;
  attachUrl(sessionId: string): string;
  createSocket?: AttachClientOptions["createSocket"];
  createTerminal(target: "main" | "editor", config: TerminalConfig): TerminalView;
  setOverlayVisible(visible: boolean): void;
  showToast(message: string): void;
  setTitle(title: string): void;
}

export interface App {
  handleKeydown(event: ShortcutEvent): boolean;
}

export function startApp(env: AppEnvironment): App {
  let connectionState: ConnectionState = "disconnected";
  let terminalTitle: string | null = null;
  const updateTitle = () => env.setTitle(formatTabTitle(connectionState, terminalTitle));

  const overlay = new EditorOverlay({
    requestEditor: () => main.requestEditor(),
    createClient: (id, onClosed) =>
      new AttachClient({
        url: env.attachUrl(id),
        token: env.token,
        createSocket: env.createSocket,
        createTerminal: (config) => env.createTerminal("editor", config),
        onStateChange: (state) => {
          if (state === "disconnected") onClosed();
        },
        onError: env.showToast,
        onExit: (code) => {
          if (code === EXIT_NOT_EXECUTABLE || code === EXIT_NOT_FOUND) {
            env.showToast(`Editor command failed (exit ${code}): check $VISUAL / $EDITOR`);
          }
        },
      }),
    setVisible: env.setOverlayVisible,
    showToast: env.showToast,
    onClosed: () => main.focus(),
  });

  const main = new AttachClient({
    url: env.attachUrl(MAIN_SESSION_ID),
    token: env.token,
    createSocket: env.createSocket,
    createTerminal: (config) => env.createTerminal("main", config),
    canSendInput: () => !overlay.isOpen(),
    onStateChange: (state) => {
      connectionState = state;
      updateTitle();
    },
    onTitle: (title) => {
      terminalTitle = title;
      updateTitle();
    },
    onError: env.showToast,
    onEditor: (id) => overlay.open(id),
  });

  main.connect();

  return { handleKeydown: (event) => overlay.handleKeydown(event) };
}
