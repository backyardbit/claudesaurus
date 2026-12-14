export function trackPreviewMotion(frame: HTMLIFrameElement) {
  const phone = matchMedia("(pointer: coarse), (max-width: 600px) and (min-resolution: 2dppx)");
  const scroller = frame.closest(".scroller");
  let visible = false;
  let scrolling = false;
  let resume: number | undefined;

  function send() {
    const paused = !visible || scrolling || document.hidden;
    frame.contentWindow?.postMessage(
      {
        claudesaurusMotion: phone.matches ? (paused ? "paused" : "limited") : "normal",
      },
      "*",
    );
  }

  function onScroll() {
    if (!phone.matches || !visible) return;
    if (!scrolling) {
      scrolling = true;
      send();
    }
    window.clearTimeout(resume);
    resume = window.setTimeout(() => {
      scrolling = false;
      send();
    }, 180);
  }

  const observer = new IntersectionObserver((entries) => {
    visible = entries.at(-1)?.isIntersecting ?? false;
    send();
  });
  observer.observe(frame);
  phone.addEventListener("change", send);
  frame.addEventListener("load", send);
  document.addEventListener("visibilitychange", send);
  scroller?.addEventListener("scroll", onScroll, { passive: true });
  send();
  return () => {
    window.clearTimeout(resume);
    observer.disconnect();
    phone.removeEventListener("change", send);
    frame.removeEventListener("load", send);
    document.removeEventListener("visibilitychange", send);
    scroller?.removeEventListener("scroll", onScroll);
  };
}
