import "./styles.css";
import { StrictMode, useEffect } from "react";
import { createRoot } from "react-dom/client";
import type { PrContext } from "~/contracts";
import { followTerminalTheme } from "../ui/theme";
import { PullRequestDetailPanel } from "./components/pullRequest/PullRequestDetailPanel";
import { ToastProvider } from "./components/ui";
import { prBridge } from "./lib/prApi";

function App({ context }: { context: PrContext }) {
  const { reference } = context;
  useEffect(() => {
    document.title = `${reference.repository}#${reference.number}`;
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey && e.key === "q") prBridge().quit();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [reference]);
  return (
    <ToastProvider>
      <PullRequestDetailPanel reference={reference} openedFromChat={context.openedFromChat} />
    </ToastProvider>
  );
}

followTerminalTheme();
const container = document.getElementById("root");
if (!container) throw new Error("The page has no #root element.");
const context = await prBridge().target();
createRoot(container).render(
  <StrictMode>
    <App context={context} />
  </StrictMode>,
);
