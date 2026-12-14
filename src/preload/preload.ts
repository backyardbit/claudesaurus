import type {} from "@zenbu-labs/pixel/preload";
import { contextBridge, type IpcRendererEvent, ipcRenderer } from "electron";
import { PR_CHANNEL, type PrBridge } from "../shared/pr";
import {
  PROJECTS_CHANNEL,
  PROJECTS_EVENT_CHANNEL,
  PROJECTS_FOCUS_CHANNEL,
  type ProjectEvent,
  type ProjectsBridge,
} from "../shared/projects";
import {
  type Bridge,
  MAIN_CHANNEL,
  type MainMessage,
  SELECTION_CHANNEL,
  UI_CHANNEL,
} from "../shared/protocol";

const bridge: Bridge = {
  caret(x, y) {
    ipcRenderer.send(UI_CHANNEL, { type: "caret", x, y });
  },
  send(message) {
    ipcRenderer.send(UI_CHANNEL, message);
  },
  subscribe(listener) {
    const handler = (_event: IpcRendererEvent, message: MainMessage) => listener(message);
    ipcRenderer.on(MAIN_CHANNEL, handler);
    return () => ipcRenderer.removeListener(MAIN_CHANNEL, handler);
  },
};

const prBridge: PrBridge = {
  target: () => ipcRenderer.invoke(PR_CHANNEL, "target"),
  call: (method, input) => ipcRenderer.invoke(PR_CHANNEL, "call", method, input),
  handoff: (input) => ipcRenderer.invoke(PR_CHANNEL, "handoff", input),
  copy: (text) => ipcRenderer.send(PR_CHANNEL, "copy", text),
  quit: () => ipcRenderer.send(PR_CHANNEL, "quit"),
};

const projectsBridge: ProjectsBridge = {
  start: () => ipcRenderer.invoke(PROJECTS_CHANNEL, "start"),
  call: (method, input) => ipcRenderer.invoke(PROJECTS_CHANNEL, "call", method, input),
  watch: (projectId) => ipcRenderer.send(PROJECTS_CHANNEL, "watch", projectId),
  subscribe(listener) {
    const handler = (_event: IpcRendererEvent, event: ProjectEvent) => listener(event);
    ipcRenderer.on(PROJECTS_EVENT_CHANNEL, handler);
    return () => ipcRenderer.removeListener(PROJECTS_EVENT_CHANNEL, handler);
  },
  onFocus(listener) {
    const handler = (_event: IpcRendererEvent, focused: boolean) => listener(focused);
    ipcRenderer.on(PROJECTS_FOCUS_CHANNEL, handler);
    return () => ipcRenderer.removeListener(PROJECTS_FOCUS_CHANNEL, handler);
  },
  report: (status) => ipcRenderer.send(PROJECTS_CHANNEL, "report", status),
  open: (url) => ipcRenderer.send(PROJECTS_CHANNEL, "open", url),
  copy: (text) => ipcRenderer.send(PROJECTS_CHANNEL, "copy", text),
  quit: () => ipcRenderer.send(PROJECTS_CHANNEL, "quit"),
};

if (window === window.top) {
  contextBridge.exposeInMainWorld("claudesaurus", bridge);
  contextBridge.exposeInMainWorld("claudesaurusPr", prBridge);
  contextBridge.exposeInMainWorld("claudesaurusProjects", projectsBridge);
  type Theme = NonNullable<ReturnType<typeof pixel.theme>> & { selection?: number[] | null };
  const fromUrl = (): Theme | null => {
    try {
      return JSON.parse(new URLSearchParams(location.search).get("theme") ?? "null");
    } catch {
      return null;
    }
  };
  let selected = fromUrl();
  const subscribers = new Set<(theme: Theme) => void>();
  const withSelection = (theme: Theme | null) =>
    theme &&
    selected &&
    theme.background.join() === selected.background.join() &&
    theme.foreground.join() === selected.foreground.join()
      ? { ...theme, selection: selected.selection }
      : theme;
  const publish = (theme: Theme | null) => {
    const merged = withSelection(theme);
    if (merged) for (const subscriber of subscribers) subscriber(merged);
  };
  pixel.onTheme(publish);
  ipcRenderer.on(SELECTION_CHANNEL, (_event: IpcRendererEvent, theme: Theme) => {
    selected = theme;
    publish(pixel.theme());
  });
  contextBridge.exposeInMainWorld("pixel", {
    theme: () => withSelection(pixel.theme()),
    onTheme(subscriber: (theme: Theme) => void) {
      subscribers.add(subscriber);
      return () => subscribers.delete(subscriber);
    },
    quit: () => pixel.quit(),
  });
}
