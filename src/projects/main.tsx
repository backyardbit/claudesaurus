import { mountViewer } from "../shared/viewer";
import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import "./styles.css";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { followTerminalTheme } from "../ui/theme";
import { App } from "./App";

mountViewer();
followTerminalTheme();
const container = document.getElementById("root");
if (!container) throw new Error("The page has no #root element.");
createRoot(container).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
