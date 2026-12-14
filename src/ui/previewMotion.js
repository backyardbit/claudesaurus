(() => {
  const request = window.requestAnimationFrame.bind(window);
  const cancel = window.cancelAnimationFrame.bind(window);
  const pending = new Map();
  let next = 0;
  let scheduled = null;
  let last = -Infinity;
  let mode = "normal";

  function schedule() {
    if (mode === "paused" || scheduled !== null || !pending.size) return;
    scheduled = request(draw);
  }

  function draw(now) {
    scheduled = null;
    if (mode === "limited" && now - last < 1000 / 12 - 0.5) {
      schedule();
      return;
    }
    last = now;
    const batch = Array.from(pending.keys());
    for (const id of batch) {
      const callback = pending.get(id);
      if (!callback) continue;
      pending.delete(id);
      try {
        callback(now);
      } catch (error) {
        window.reportError(error);
      }
    }
  }

  window.requestAnimationFrame = (callback) => {
    const id = ++next;
    pending.set(id, callback);
    schedule();
    return id;
  };
  window.cancelAnimationFrame = (id) => {
    pending.delete(id);
    if (!pending.size && scheduled !== null) {
      cancel(scheduled);
      scheduled = null;
    }
  };

  addEventListener("message", (event) => {
    if (event.source !== parent) return;
    const value = event.data?.claudesaurusMotion;
    if (!["normal", "limited", "paused"].includes(value) || mode === value) return;
    mode = value;
    document.documentElement.toggleAttribute("data-chat-paused", mode === "paused");
    if (scheduled !== null) cancel(scheduled);
    scheduled = null;
    schedule();
  });
})();
