import { startApp } from "./app.ts";
import { resolveToken } from "./token.ts";
import { createXtermTerminal } from "./xterm-adapter.ts";
import { DEFAULT_FONT_FAMILY, DEFAULT_FONT_SIZE } from "./xterm-engine.ts";

const TOAST_DURATION_MS = 4000;

function createToast(element: HTMLElement): (message: string) => void {
  let timer: ReturnType<typeof setTimeout> | undefined;
  return (message: string) => {
    element.dataset.visible = "true";
    queueMicrotask(() => {
      element.textContent = message;
    });
    clearTimeout(timer);
    timer = setTimeout(() => {
      element.dataset.visible = "false";
    }, TOAST_DURATION_MS);
  };
}

function loadFonts(): Promise<void> {
  return new Promise((resolve) => {
    const link = document.createElement("link");
    link.rel = "stylesheet";
    link.href = "/fonts/fonts.css";
    const loaded = () => resolve();
    link.onload = () => {
      document.fonts.load(`${DEFAULT_FONT_SIZE}px ${DEFAULT_FONT_FAMILY}`).then(loaded, loaded);
    };
    link.onerror = loaded;
    document.head.appendChild(link);
  });
}

function requireElement(id: string): HTMLElement {
  const element = document.getElementById(id);
  if (!element) throw new Error(`#${id} element not found`);
  return element;
}

async function main() {
  const container = requireElement("terminal");
  const token = resolveToken({
    location: window.location,
    history: window.history,
    storage: () => window.sessionStorage,
  });
  if (!token) {
    const notice = document.createElement("p");
    notice.className = "notice";
    notice.textContent = "No access token. Open the URL printed by kastty.";
    container.replaceChildren(notice);
    return;
  }

  await loadFonts();

  const overlay = requireElement("editor-overlay");
  const editorTerminal = requireElement("editor-terminal");
  const scheme = window.location.protocol === "https:" ? "wss" : "ws";

  const app = startApp({
    token,
    attachUrl: (sessionId) => `${scheme}://${window.location.host}/attach/${encodeURIComponent(sessionId)}`,
    createTerminal(target, config) {
      return createXtermTerminal(target === "main" ? container : editorTerminal, config);
    },
    setOverlayVisible(visible) {
      overlay.dataset.active = String(visible);
    },
    showToast: createToast(requireElement("toast")),
    setTitle(title) {
      document.title = title;
    },
  });

  window.addEventListener(
    "keydown",
    (event) => {
      if (!app.handleKeydown(event)) return;
      event.preventDefault();
      event.stopPropagation();
    },
    { capture: true },
  );
}

main().catch(console.error);
