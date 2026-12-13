import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import "katex/dist/katex.min.css";
import "./styles.css";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { createStore, installStore } from "./store";
import { followTerminalTheme } from "./theme";

followTerminalTheme();

const container = document.getElementById("root");
if (!container) throw new Error("The page has no #root element.");

const handler = window.webkit?.messageHandlers?.chat;
const native =
  handler && window === window.top ? (await import("./native")).createNativeBridge(handler) : null;
const bridge = native?.bridge ?? (await import("./mock")).createMockBridge();
const store = createStore(bridge, native?.backup);
installStore(store);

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
  <StrictMode>{native ? <native.Root store={store} connection={native} /> : <App />}</StrictMode>,
);
