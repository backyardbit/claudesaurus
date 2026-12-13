import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import "katex/dist/katex.min.css";
import "./styles.css";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import type { Bridge } from "../shared/protocol";
import { App } from "./App";
import { createStore, installStore } from "./store";
import { followTerminalTheme } from "./theme";

declare global {
  interface Window {
    claudesaurus?: Bridge;
  }
}

followTerminalTheme();

const container = document.getElementById("root");
if (!container) throw new Error("The page has no #root element.");

const bridge = window.claudesaurus ?? (await import("./mock")).createMockBridge();
const store = createStore(bridge, (queue) => bridge.send({ type: "backup", queue }));
installStore(store);
document.addEventListener("visibilitychange", () => store.park(document.hidden));

let lookedAt = 0;
function looked() {
  if (Date.now() - lookedAt < 5000) return;
  lookedAt = Date.now();
  bridge.send({ type: "looked" });
}
for (const event of ["pointerdown", "pointermove", "wheel", "keydown"]) {
  window.addEventListener(event, looked, { passive: true });
}
createRoot(container).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
