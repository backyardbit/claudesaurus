import path from "node:path";
import { createRoot, type RootOptions, type WebViewProps } from "@zenbu-labs/pixel";

const ZOOM = new Map<string, -1 | 0 | 1>([
  ["=", 1],
  ["+", 1],
  ["-", -1],
  ["0", 0],
]);

export function openPage(
  options: Pick<RootOptions, "name" | "onFocus" | "onResize"> & {
    html: string;
    onQuit: () => void;
  },
) {
  const root = createRoot({
    name: options.name,
    devtools: false,
    onResize: options.onResize,
    onFocus: options.onFocus,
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

  const inRex = Boolean(process.env.REX_BLOCK);
  if (inRex) root.setClearColor([0, 0, 0, 0]);
  const pageOptions: Omit<WebViewProps, "src" | "hidden" | "autoFocus"> = {
    preload: path.join(__dirname, "preload.cjs"),
    onOpenWindow: () => "deny",
  };
  if (inRex) {
    pageOptions.style = { width: "100%", height: "100%", cornerRadius: 10 * root.displayScale };
  }
  const view = root.loadFile(path.join(__dirname, options.html), pageOptions);
  view.webContents.on("did-finish-load", () => {
    view.webContents.setZoomFactor(root.info.basePx / root.displayScale / 13);
  });
  return { root, view };
}
