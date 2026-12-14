import { useLayoutEffect, useRef } from "react";

export function PixelRain() {
  const canvas = useRef<HTMLCanvasElement>(null);
  useLayoutEffect(() => {
    const el = canvas.current;
    const ctx = el?.getContext("2d");
    if (!el || !ctx) return;
    function paint() {
      if (!el || !ctx) return;
      const width = el.clientWidth;
      const height = el.clientHeight;
      const scale = window.devicePixelRatio;
      el.width = Math.round(width * scale);
      el.height = Math.round(height * scale);
      ctx.scale(scale, scale);
      ctx.shadowColor = "white";
      ctx.fillStyle = "white";
      const pitch = 3.5;
      for (let x = 1; x < width; x += pitch) {
        for (
          let head = Math.random() * 80;
          head < height + pitch * 6;
          head += 50 + Math.random() * 65
        ) {
          const intensity = 0.4 + Math.random() * 0.6;
          for (let lag = 0; lag < 6; lag++) {
            ctx.globalAlpha = intensity * (lag === 0 ? 1 : 0.5 * (1 - lag / 6) ** 2);
            ctx.shadowBlur = lag === 0 ? 4 : 0;
            ctx.fillRect(x, Math.round(head / pitch) * pitch - lag * pitch, 2.4, 2.4);
          }
        }
      }
    }
    const resize = new ResizeObserver(paint);
    resize.observe(el);
    el.getBoundingClientRect();
    el.style.transform = "translateY(0)";
    return () => resize.disconnect();
  }, []);
  return <canvas ref={canvas} />;
}
