import { mountViewer } from "../shared/viewer";
import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import "./styles.css";
import { StrictMode, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import type { PrContext } from "~/contracts";
import { PR_FRAME_REQUEST } from "../shared/prFrame";
import { followTerminalTheme } from "../ui/theme";
import { PullRequestDetailPanel } from "./components/pullRequest/PullRequestDetailPanel";
import { ToastProvider } from "./components/ui";
import { prBridge, subscribePrTarget } from "./lib/prApi";

const embedded = window !== window.top;

function isEditableElement(target: EventTarget | null) {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || target.isContentEditable;
}

function App({ initialContext }: { initialContext: PrContext }) {
  const [context, setContext] = useState(initialContext);
  const { reference } = context;

  useEffect(() => subscribePrTarget(setContext), []);

  useEffect(() => {
    if (!embedded) {
      document.title = `${reference.repository}#${reference.number}`;
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey && e.key === "q") {
        prBridge().quit();
        return;
      }
      if (!embedded) return;
      if ((e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey && e.key === ".") {
        e.preventDefault();
        window.parent.postMessage({ channel: PR_FRAME_REQUEST, op: "toggle" }, "*");
        return;
      }
      if (
        e.key === "Escape" &&
        !e.defaultPrevented &&
        !e.metaKey &&
        !e.ctrlKey &&
        !e.altKey &&
        !isEditableElement(document.activeElement)
      ) {
        window.parent.postMessage({ channel: PR_FRAME_REQUEST, op: "escape" }, "*");
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [reference]);

  return (
    <ToastProvider>
      <PullRequestDetailPanel
        key={`${reference.repository}#${reference.number}`}
        reference={reference}
        openedFromChat={context.openedFromChat}
        embedded={embedded}
      />
    </ToastProvider>
  );
}

mountViewer();
followTerminalTheme();
const container = document.getElementById("root");
if (!container) throw new Error("The page has no #root element.");
const initialContext = await prBridge().target();
createRoot(container).render(
  <StrictMode>
    <App initialContext={initialContext} />
  </StrictMode>,
);
