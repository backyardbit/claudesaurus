(() => {
  const config = globalThis.__GOLDEN__ ?? {};
  let seed = 0x5eed;
  Math.random = () => {
    seed = (seed + 0x6d2b79f5) | 0;
    let t = seed;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  if (window !== window.top) return;

  if (config.previewClock) {
    const set = Element.prototype.setAttribute;
    Element.prototype.setAttribute = function (name, value) {
      if (this instanceof HTMLIFrameElement && name.toLowerCase() === "srcdoc") {
        window.__goldenPreviewAt = undefined;
        value = config.previewClock + value;
      }
      return set.call(this, name, value);
    };
    window.addEventListener("message", (event) => {
      if (event.source === document.querySelector("iframe.html-frame")?.contentWindow) {
        if (event.data?.goldenPreviewAt) window.__goldenPreviewAt = event.data.goldenPreviewAt;
      }
    });
  }

  const epoch = config.epoch ?? Date.parse("2026-12-01T12:00:00Z");
  const resolve = (value) => {
    if (Array.isArray(value)) return value.map(resolve);
    if (value instanceof Object) {
      if ("$now" in value) return epoch + value.$now;
      if ("$iso" in value) return new Date(epoch + value.$iso).toISOString();
      return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, resolve(v)]));
    }
    return value;
  };

  const chat = config.chat ? resolve(config.chat) : null;
  if (chat) {
    const listeners = new Set();
    const sent = [];
    const emit = (message) => {
      for (const listener of listeners) listener(message);
    };
    const play = (steps = []) => {
      let at = 0;
      for (const [delay, message] of steps) {
        at += delay;
        if (at === 0) emit(message);
        else setTimeout(() => emit(message), at);
      }
    };
    window.__goldenSent = sent;
    window.__goldenEmit = (message) => emit(resolve(message));
    window.claudesaurus = {
      send(message) {
        sent.push(message);
        setTimeout(() => {
          if (message.type === "ready") play(chat.messages);
          play(chat.replies?.[message.type]);
        }, 0);
      },
      subscribe(listener) {
        listeners.add(listener);
        return () => listeners.delete(listener);
      },
    };
  }

  if (config.projects) {
    const calls = resolve(config.projects);
    window.claudesaurusProjects = {
      start: async () => calls.start,
      call: async (method) => structuredClone(calls[method]),
      watch: () => {},
      subscribe: () => () => {},
      onFocus: () => () => {},
      report: () => {},
      open: () => {},
      copy: () => {},
      quit: () => {},
    };
  }

  const pr = config.pr ? resolve(config.pr) : null;
  if (pr) {
    const answer = (value) =>
      value?.$error ? Promise.reject(new Error(value.$error)) : Promise.resolve(value);
    window.claudesaurusPr = {
      target: () => answer(pr.target),
      call: (method, input) => {
        const keyed = pr.calls?.[`${method}:${JSON.stringify(input)}`];
        const value = keyed ?? pr.calls?.[method];
        return value === undefined
          ? new Promise(() => {})
          : answer(value).then((v) => structuredClone(v));
      },
      handoff: () =>
        answer({
          chat: "opened-from",
          cwd: "/home/you/work/my-app",
          branch: null,
          isOnPullRequestHead: true,
        }),
      copy: () => {},
      quit: () => {},
    };
  }
})();
