import { useEffect, useRef, useState } from "react";
import {
  dust,
  ease,
  leg,
  n,
  Rex,
  type RexPose,
  rotate,
  scaleAbout,
  span,
  TAU,
  translate,
} from "./Dinosaur";

const DINO_SECONDS = 4.4;
const FRAME_MS = 1000 / 30;
const STILL_MS = 3000;
const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
const DINO_WIDTH = 170;
const UNIT = DINO_WIDTH / 64;
const HEADROOM = 12;
const FEET = 37.3;
const BUBBLE_ROOM = 190;
const HOPS_AT = 1.7;
const HOP_SECONDS = 0.6;
const HOPS = 2;
const GRAVITY = 0.22;
const FALL = 3.4;

type Stage = { ground: number; left: number; right: number; width: number; height: number };
type Bit = {
  x: number;
  y: number;
  vx: number;
  vy: number;
  width: number;
  height: number;
  spin: number;
  spinSpeed: number;
  flip: number;
  flipSpeed: number;
  color: string;
  round: boolean;
};

function measureStage(): Stage {
  const { innerWidth: width, innerHeight: height } = window;
  const c = document.querySelector(".composer-wrap")?.getBoundingClientRect();
  return c
    ? { ground: c.top, left: c.left, right: c.right, width, height }
    : { ground: height - 80, left: 24, right: width - 24, width, height };
}

function partyAt(t: number, stage: Stage) {
  const middle = (stage.left + stage.right) / 2 - DINO_WIDTH / 2;
  const from = Math.max(-DINO_WIDTH - 20, middle - 640);
  const to = Math.min(stage.width + 20, middle + 900);
  let x = middle;
  let pace = 0;
  let stepsPerSecond = 3;
  if (t < 1.5) {
    x = from + (middle - from) * (1 - (1 - t / 1.5) ** 2);
    pace = 1 - ease(span(t, 1.1, 1.5));
  } else if (t >= 3.2) {
    x = middle + (to - middle) * span(t, 3.2, DINO_SECONDS - 0.1) ** 2;
    pace = 1.3 * ease(span(t, 3.2, 3.4));
    stepsPerSecond = 3.6;
  }
  const stride = t * TAU * stepsPerSecond;
  const hopping = !still && t >= HOPS_AT && t < HOPS_AT + HOPS * HOP_SECONDS;
  const hop = hopping ? ((t - HOPS_AT) / HOP_SECONDS) % 1 : 0;
  const air = Math.sin(hop * Math.PI);
  const landing = hopping ? Math.max(0, 1 - Math.min(hop, 1 - hop) / 0.1) : 0;
  const crouch = Math.sin(Math.PI * span(t, HOPS_AT - 0.15, HOPS_AT)) + 0.8 * landing;
  const roar = still ? 1 : ease(span(t, 1.6, 1.75)) - ease(span(t, 2.95, 3.15));
  const wave = t * TAU * 4.5;
  const lift = 13 * air;
  const rex: RexPose = {
    farLeg: leg(stride + Math.PI, 26 * pace, 2.4 * pace, 29.5, 24, -16 * air),
    nearLeg: leg(stride, 26 * pace, 2.4 * pace, 33.2, 25, 14 * air),
    torso: translate(0, pace * (0.5 - 1.1 * Math.abs(Math.cos(stride))) + 1.6 * crouch),
    head: rotate(
      3 * pace * Math.sin(2 * stride - 0.6) - 10 * roar + 2 * roar * Math.sin(wave),
      42,
      13,
    ),
    jaw: rotate(
      8 * pace * Math.max(0, Math.sin(2 * stride + 1)) + roar * (18 + 5 * Math.sin(wave * 1.2)),
      42,
      14,
    ),
    tail: rotate(7 * pace * Math.sin(stride) + 12 * roar * Math.sin(t * TAU * 3), 27, 21),
    arm: rotate(
      25 * Math.sin(2 * stride) * (1 - roar) + roar * (-20 + 40 * Math.sin(wave)),
      38.6,
      21.4,
    ),
    eyeWhite: "2.1",
    pupil: "1.15",
    blink: t % 2.9 < 0.14,
    happy: roar > 0.5,
    maw: n(roar),
    dust: dust(stride, pace),
    lift: translate(0, -lift),
    shadow: scaleAbout(1 - 0.35 * air, 32, 37.3),
  };
  return {
    x,
    opacity: Math.min(span(t, 0, 0.15), 1 - span(t, DINO_SECONDS - 0.15, DINO_SECONDS)),
    lift,
    bubble: still ? 1 : ease(span(t, 1.75, 1.9)) * (1 - ease(span(t, 3, 3.2))),
    wobble: hopping ? -12 * Math.sin(hop * TAU) : 0,
    rex,
  };
}

function confettiColors() {
  const style = getComputedStyle(document.documentElement);
  return [
    ...["--accent", "--blue", "--green", "--yellow", "--red"]
      .map((name) => style.getPropertyValue(name).trim())
      .filter(Boolean),
    "#8250df",
  ];
}

function volley(stage: Stage, count: number, colors: string[]) {
  const speed = Math.sqrt(2 * GRAVITY * stage.ground * 0.6);
  const bits: Bit[] = [];
  for (const [x, aim] of [
    [stage.left + 24, -Math.PI / 2 + 0.45],
    [stage.right - 24, -Math.PI / 2 - 0.45],
  ] as const) {
    for (let i = 0; i < count; i++) {
      const angle = aim + (Math.random() - 0.5) * 0.75;
      const v = speed * (0.55 + Math.random() * 0.6);
      bits.push({
        x,
        y: stage.ground,
        vx: Math.cos(angle) * v,
        vy: Math.sin(angle) * v,
        width: 6 + Math.random() * 4,
        height: 3.5 + Math.random() * 3,
        spin: Math.random() * TAU,
        spinSpeed: (Math.random() - 0.5) * 0.3,
        flip: Math.random() * TAU,
        flipSpeed: 0.1 + Math.random() * 0.2,
        color: colors[i % colors.length] ?? "#d97757",
        round: Math.random() < 0.2,
      });
    }
  }
  return bits;
}

function drawConfetti(ctx: CanvasRenderingContext2D, bits: Bit[], steps: number, stage: Stage) {
  ctx.clearRect(0, 0, stage.width, stage.height);
  let flying = false;
  for (const b of bits) {
    if (b.y > stage.height + 20) continue;
    b.vx *= 0.985 ** steps;
    b.vy = Math.min(b.vy + GRAVITY * steps, FALL);
    b.x += (b.vx + Math.sin(b.flip) * 0.6) * steps;
    b.y += b.vy * steps;
    b.spin += b.spinSpeed * steps;
    b.flip += b.flipSpeed * steps;
    flying = true;
    ctx.save();
    ctx.translate(b.x, b.y);
    ctx.rotate(b.spin);
    ctx.scale(1, Math.cos(b.flip));
    ctx.fillStyle = b.color;
    if (b.round) {
      ctx.beginPath();
      ctx.arc(0, 0, b.height * 0.7, 0, TAU);
      ctx.fill();
    } else ctx.fillRect(-b.width / 2, -b.height / 2, b.width, b.height);
    ctx.restore();
  }
  return flying;
}

export function Celebration({ pr, onEnd }: { pr: number | null; onEnd: () => void }) {
  const [stage] = useState(measureStage);
  const [seconds, setSeconds] = useState(0);
  const canvas = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    if (still) {
      const timer = window.setTimeout(onEnd, STILL_MS);
      return () => window.clearTimeout(timer);
    }
    const ctx = canvas.current?.getContext("2d");
    if (!ctx || !canvas.current) return;
    const scale = window.devicePixelRatio || 1;
    canvas.current.width = stage.width * scale;
    canvas.current.height = stage.height * scale;
    ctx.scale(scale, scale);
    const colors = confettiColors();
    const bits: Bit[] = [];
    const volleys = [HOPS_AT, HOPS_AT + HOP_SECONDS];
    const start = performance.now();
    let last = start;
    const timer = window.setInterval(() => {
      const now = performance.now();
      const t = (now - start) / 1000;
      while (volleys[0] !== undefined && t >= volleys[0]) {
        volleys.shift();
        bits.push(...volley(stage, bits.length === 0 ? 55 : 40, colors));
      }
      const flying = drawConfetti(ctx, bits, (now - last) / (1000 / 60), stage);
      last = now;
      setSeconds(Math.min(t, DINO_SECONDS));
      if (t >= DINO_SECONDS && !flying && volleys.length === 0) onEnd();
    }, FRAME_MS);
    return () => window.clearInterval(timer);
  }, [stage, onEnd]);

  const party = partyAt(still ? 2 : seconds, stage);
  const top = stage.ground - (FEET + HEADROOM) * UNIT + 3;
  return (
    <div className="celebration" aria-hidden="true">
      <canvas ref={canvas} />
      <svg
        className="dino party-dino"
        aria-hidden="true"
        viewBox={`0 ${-HEADROOM} 64 ${40 + HEADROOM}`}
        style={{ transform: `translate(${n(party.x)}px, ${n(top)}px)`, opacity: n(party.opacity) }}
      >
        <Rex
          pose={party.rex}
          hat={
            <g transform={`translate(45 4.3) rotate(${n(-14 + party.wobble)})`}>
              <clipPath id="party-hat-cone">
                <polygon points="-4,0 4,0 0,-10.5" />
              </clipPath>
              <g clipPath="url(#party-hat-cone)">
                <rect x="-5" y="-11" width="10" height="12" className="hat" />
                <rect x="-5" y="-3.4" width="10" height="1.6" className="hat-stripe" />
                <rect x="-5" y="-7" width="10" height="1.4" className="hat-stripe" />
              </g>
              <ellipse cx="0" cy="0" rx="4.4" ry=".9" className="hat-stripe" />
              <circle cx="0" cy="-10.6" r="1.5" className="hat-pompom" />
            </g>
          }
        />
      </svg>
      {party.bubble > 0 && (
        <div
          className="party-bubble"
          style={{
            left: Math.min(party.x + DINO_WIDTH - 20, stage.width - BUBBLE_ROOM),
            top: top + (HEADROOM - party.lift) * UNIT - 40,
            opacity: n(party.bubble),
            transform: `scale(${n(0.6 + 0.4 * party.bubble)})`,
          }}
        >
          {pr === null ? "Merged!" : `PR #${pr} merged!`} 🎉
        </div>
      )}
    </div>
  );
}
