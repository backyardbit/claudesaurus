import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import "katex/dist/katex.min.css";
import "./styles.css";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { connectBridge } from "./bridge";
import { createStore, installStore } from "./store";
import { followTerminalTheme } from "./theme";

followTerminalTheme();

const container = document.getElementById("root");
if (!container) throw new Error("The page has no #root element.");

const LOOK_INTERVAL_MS = 5000;

const bridge = await connectBridge();
installStore(createStore(bridge));

let lookedAt = 0;
function looked() {
  if (Date.now() - lookedAt < LOOK_INTERVAL_MS) return;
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
