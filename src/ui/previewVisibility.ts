export function trackPreviewMotion(frame: HTMLIFrameElement) {
  const phone = matchMedia("(pointer: coarse), (max-width: 600px) and (min-resolution: 2dppx)");
  const scroller = frame.closest(".scroller");
  let visible = false;
  let scrolling = false;
  let resume: number | undefined;
  let lastMode: "normal" | "limited" | "paused" | null = null;
  let observing = false;

  function post(force = false) {
    const paused = !visible || scrolling || document.hidden;
    const next = phone.matches ? (paused ? "paused" : "limited") : "normal";
    if (!force && next === lastMode) return;
    lastMode = next;
    frame.contentWindow?.postMessage({ claudesaurusMotion: next }, "*");
  }

  function onScroll() {
    if (!phone.matches || !visible) return;
    if (!scrolling) {
      scrolling = true;
      post();
    }
    window.clearTimeout(resume);
    resume = window.setTimeout(() => {
      scrolling = false;
      post();
    }, 180);
  }

  const observer = new IntersectionObserver((entries) => {
    visible = entries.at(-1)?.isIntersecting ?? false;
    post();
  });

  function syncListeners() {
    if (phone.matches && !observing) {
      observing = true;
      observer.observe(frame);
      scroller?.addEventListener("scroll", onScroll, { passive: true });
      document.addEventListener("visibilitychange", onVisibility);
    } else if (!phone.matches && observing) {
      observing = false;
      window.clearTimeout(resume);
      scrolling = false;
      observer.unobserve(frame);
      scroller?.removeEventListener("scroll", onScroll);
      document.removeEventListener("visibilitychange", onVisibility);
    }
    post();
  }

  function onVisibility() {
    post();
  }

  function onLoad() {
    post(true);
  }

  phone.addEventListener("change", syncListeners);
  frame.addEventListener("load", onLoad);
  syncListeners();
  return () => {
    window.clearTimeout(resume);
    observer.disconnect();
    phone.removeEventListener("change", syncListeners);
    frame.removeEventListener("load", onLoad);
    document.removeEventListener("visibilitychange", onVisibility);
    scroller?.removeEventListener("scroll", onScroll);
  };
}
