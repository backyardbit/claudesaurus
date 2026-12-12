// The page's preload, run by the CEF helper in the main frame before the page's own scripts.
// It gives the page what src/preload/preload.ts and PixelGUI's API preload give it under Electron:
// window.claudesaurus, window.claudesaurusPr, window.claudesaurusProjects and window.pixel, with
// the same methods and the same channels. Messages cross as JSON: native.send(channel, args) is
// ipcRenderer.send, native.invoke(id, channel, args) is ipcRenderer.invoke, and the function
// returned here receives the main process's messages and replies.
(function (native, themeJson) {
  "use strict";
  const UI_CHANNEL = "claudesaurus:ui";
  const MAIN_CHANNEL = "claudesaurus:main";
  const PR_CHANNEL = "claudesaurus:pr";
  const PROJECTS_CHANNEL = "claudesaurus:projects";
  const PROJECTS_EVENT_CHANNEL = "claudesaurus:projects:event";
  const PROJECTS_FOCUS_CHANNEL = "claudesaurus:projects:focus";
  const THEME_CHANNEL = "pixel:theme";
  const QUIT_CHANNEL = "pixel:quit";

  const listeners = new Map();
  const pending = new Map();
  let nextRequest = 1;

  const send = (channel, ...args) => native.send(channel, JSON.stringify(args));
  const invoke = (channel, ...args) =>
    new Promise((resolve, reject) => {
      const id = nextRequest++;
      pending.set(id, { resolve, reject, channel });
      native.invoke(id, channel, JSON.stringify(args));
    });
  // ipcRenderer.on; each listener gets its own copy, as contextBridge clones per call.
  const on = (channel, listener) => {
    let set = listeners.get(channel);
    if (!set) listeners.set(channel, (set = new Set()));
    set.add(listener);
    return () => set.delete(listener);
  };
  const expose = (name, api) =>
    Object.defineProperty(window, name, {
      value: Object.freeze(api),
      enumerable: true,
      configurable: false,
      writable: false,
    });

  expose("claudesaurus", {
    send(message) {
      send(UI_CHANNEL, message);
    },
    subscribe(listener) {
      return on(MAIN_CHANNEL, listener);
    },
  });

  expose("claudesaurusPr", {
    target: () => invoke(PR_CHANNEL, "target"),
    call: (method, input) => invoke(PR_CHANNEL, "call", method, input),
    handoff: (input) => invoke(PR_CHANNEL, "handoff", input),
    copy: (text) => send(PR_CHANNEL, "copy", text),
    quit: () => send(PR_CHANNEL, "quit"),
  });

  expose("claudesaurusProjects", {
    start: () => invoke(PROJECTS_CHANNEL, "start"),
    call: (method, input) => invoke(PROJECTS_CHANNEL, "call", method, input),
    watch: (projectId) => send(PROJECTS_CHANNEL, "watch", projectId),
    subscribe: (listener) => on(PROJECTS_EVENT_CHANNEL, listener),
    onFocus: (listener) => on(PROJECTS_FOCUS_CHANNEL, listener),
    report: (status) => send(PROJECTS_CHANNEL, "report", status),
    open: (url) => send(PROJECTS_CHANNEL, "open", url),
    copy: (text) => send(PROJECTS_CHANNEL, "copy", text),
    quit: () => send(PROJECTS_CHANNEL, "quit"),
  });

  let theme = themeJson || null;
  const themeSubscribers = new Set();
  const copyTheme = () => (theme ? JSON.parse(theme) : null);
  listeners.set(THEME_CHANNEL, new Set());
  expose("pixel", {
    theme: copyTheme,
    onTheme(subscriber) {
      themeSubscribers.add(subscriber);
      if (theme) {
        try {
          subscriber(copyTheme());
        } catch {}
      }
      return () => themeSubscribers.delete(subscriber);
    },
    quit: () => send(QUIT_CHANNEL),
  });

  return function deliver(kind, a, b, c) {
    if (kind === "message") {
      if (a === THEME_CHANNEL) {
        theme = b;
        for (const subscriber of [...themeSubscribers]) {
          try {
            subscriber(copyTheme());
          } catch {}
        }
        return;
      }
      const set = listeners.get(a);
      if (!set) return;
      for (const listener of [...set]) {
        try {
          listener(JSON.parse(b));
        } catch (error) {
          reportError(error);
        }
      }
      return;
    }
    if (kind === "reply") {
      const request = pending.get(a);
      if (!request) return;
      pending.delete(a);
      if (b) request.resolve(c === "" ? undefined : JSON.parse(c));
      else request.reject(new Error(`Error invoking remote method '${request.channel}': ${c}`));
    }
  };
});
