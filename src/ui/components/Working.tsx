import { memo, useEffect, useRef, useState } from "react";
import { formatDuration } from "../format";
import { Dinosaur } from "./Dinosaur";

const WORDS =
  "Stomping Roaring Hatching Fossilizing Excavating Foraging Grazing Lumbering Stampeding Basking Nesting Chomping Thundering Prowling Unearthing Evolving Migrating Rumbling Tromping Fern-munching Swamp-wading Tail-swishing Bone-digging Meteor-dodging Egg-sitting Paleontologizing".split(
    " ",
  );

const FRAME_MS = 1000 / 12;
const SCROLL_RESUME_MS = 180;
const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;

export const Working = memo(function Working({ since }: { since: number }) {
  const root = useRef<HTMLDivElement>(null);
  const [now, setNow] = useState(Date.now());
  const [firstWord] = useState(() => Math.floor(Math.random() * WORDS.length));
  useEffect(() => {
    const el = root.current;
    if (!el) return;
    const scroller = el.closest(".scroller");
    const tick = () => setNow(Date.now());
    let timer: number | undefined;
    let resume: number | undefined;
    let visible = false;
    let scrolling = false;

    const sync = () => {
      window.clearInterval(timer);
      timer = undefined;
      if (visible && !scrolling && !document.hidden) {
        tick();
        timer = window.setInterval(tick, still ? 1000 : FRAME_MS);
      }
    };

    const onScroll = () => {
      if (!visible) return;
      if (!scrolling) {
        scrolling = true;
        sync();
      }
      window.clearTimeout(resume);
      resume = window.setTimeout(() => {
        scrolling = false;
        sync();
      }, SCROLL_RESUME_MS);
    };

    const observer = new IntersectionObserver((entries) => {
      visible = entries.at(-1)?.isIntersecting ?? false;
      sync();
    });
    observer.observe(el);
    document.addEventListener("visibilitychange", sync);
    scroller?.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      observer.disconnect();
      document.removeEventListener("visibilitychange", sync);
      scroller?.removeEventListener("scroll", onScroll);
      window.clearInterval(timer);
      window.clearTimeout(resume);
    };
  }, []);
  const elapsed = Math.max(0, now - since);
  const seconds = Math.floor(elapsed / 1000);
  const word = WORDS[(firstWord + Math.floor(seconds / 12)) % WORDS.length];
  return (
    <div ref={root} className="working">
      <Dinosaur seconds={still ? 9 : (Math.floor(elapsed / FRAME_MS) * FRAME_MS) / 1000} />
      {word}… <span className="dim">{formatDuration(seconds * 1000)} · esc to stop</span>
    </div>
  );
});
