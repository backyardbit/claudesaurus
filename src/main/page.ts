import path from "node:path";
import { pathToFileURL } from "node:url";
import { createRoot, type RootOptions, type WebViewProps } from "@zenbu-labs/pixel";
import { nativeTheme } from "electron";
import { SELECTION_CHANNEL } from "../shared/protocol";
import { rexBlock, setBlockTheme } from "./rexPanes";
import {
  hexColor,
  readRexSelection,
  resolveInitialTheme,
  saveCachedTheme,
  type TerminalTheme,
  themeFromEngineColors,
} from "./theme";

const ZOOM = new Map<string, -1 | 0 | 1>([
  ["=", 1],
  ["+", 1],
  ["-", -1],
  ["0", 0],
]);

export function openPage(
  options: Pick<RootOptions, "name" | "onFocus" | "onResize" | "stream"> & {
    html: string;
    onQuit: () => void;
    onTheme?: (theme: TerminalTheme) => void;
  },
) {
  let currentTheme: TerminalTheme | null = null;
  let sendSelection = (_theme: TerminalTheme) => {};
  const inRex = Boolean(rexBlock);
  const withSelection = (theme: TerminalTheme): TerminalTheme =>
    inRex && !theme.selection ? { ...theme, selection: readRexSelection(theme) } : theme;
  const root = createRoot({
    name: options.name,
    stream: options.stream,
    sessionEnv: options.stream
      ? { ...process.env, PIXEL_TERMINAL_FEATURES: "local-terminal" }
      : undefined,
    devtools: false,
    onResize: options.onResize,
    onFocus: options.onFocus,
    onColors(colors) {
      const fromEngine = themeFromEngineColors(colors);
      if (!fromEngine) return;
      const updated = withSelection(fromEngine);
      currentTheme = updated;
      saveCachedTheme(updated);
      options.onTheme?.(updated);
      sendSelection(updated);
    },
    onKey(event) {
      if (event.kind !== "press" || !event.mods.ctrl) return;
      if (event.key === "q") {
        options.onQuit();
        return true;
      }
      const zoom = ZOOM.get(event.key);
      if (zoom !== undefined) {
        view.zoom(zoom);
        return true;
      }
    },
  });

  if (inRex) root.setClearColor([0, 0, 0, 0]);
  const fromEngine = themeFromEngineColors(root.info.colors);
  const resolved = resolveInitialTheme({
    engineColors: root.info.colors,
    inRex,
    shouldUseDarkColors: nativeTheme.shouldUseDarkColors,
  });
  const initialTheme = resolved && withSelection(resolved);
  if (fromEngine && initialTheme) saveCachedTheme(initialTheme);
  currentTheme = initialTheme;
  if (rexBlock && !fromEngine && initialTheme) void setBlockTheme(rexBlock, initialTheme);

  const pageOptions: Omit<WebViewProps, "src" | "hidden" | "autoFocus"> = {
    preload: path.join(__dirname, "preload.cjs"),
    onOpenWindow: () => "deny",
    browserWindowOptions: initialTheme
      ? { backgroundColor: hexColor(initialTheme.background) }
      : undefined,
  };
  if (inRex) {
    pageOptions.style = { width: "100%", height: "100%", cornerRadius: 10 * root.displayScale };
  }
  const url = pathToFileURL(path.resolve(__dirname, options.html));
  if (inRex && process.env.CLAUDESAURUS_SCROLL_GUTTERS !== "0")
    url.searchParams.set("scrollGutters", "1");
  if (initialTheme) url.searchParams.set("theme", JSON.stringify(initialTheme));
  const view = root.loadURL(url.href, pageOptions);
  view.webContents.on("did-finish-load", () => {
    view.webContents.setZoomFactor(root.info.basePx / root.displayScale / 13);
  });
  sendSelection = (theme) => view.webContents.send(SELECTION_CHANNEL, theme);
  return { root, view, theme: () => currentTheme };
}
