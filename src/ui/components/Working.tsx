import { memo, useEffect, useRef, useState } from "react";
import { formatDuration } from "../format";
import { Dinosaur } from "./Dinosaur";

const WORDS =
  "Stomping Roaring Hatching Fossilizing Excavating Foraging Grazing Lumbering Stampeding Basking Nesting Chomping Thundering Prowling Unearthing Evolving Migrating Rumbling Tromping Fern-munching Swamp-wading Tail-swishing Bone-digging Meteor-dodging Egg-sitting Paleontologizing".split(
    " ",
  );

const FRAME_MS = 1000 / 12;
const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;

export const Working = memo(function Working({ since }: { since: number }) {
  const root = useRef<HTMLDivElement>(null);
  const [now, setNow] = useState(Date.now());
  const [firstWord] = useState(() => Math.floor(Math.random() * WORDS.length));
  useEffect(() => {
    if (!root.current) return;
    const tick = () => setNow(Date.now());
    let timer: number | undefined;
    const observer = new IntersectionObserver((entries) => {
      window.clearInterval(timer);
      if (entries.at(-1)?.isIntersecting) {
        tick();
        timer = window.setInterval(tick, still ? 1000 : FRAME_MS);
      }
    });
    observer.observe(root.current);
    return () => {
      observer.disconnect();
      window.clearInterval(timer);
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
