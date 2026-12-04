import { useId, useLayoutEffect, useRef, useState } from "react";
import "../glass.css";

const RIM_WIDTH = 22;
const BEND = 56;
const NEUTRAL = 128;

type Lens = { width: number; height: number; map: string };

function rimNormal(x: number, y: number, width: number, height: number, radius: number) {
  const fromCenterX = x + 0.5 - width / 2;
  const fromCenterY = y + 0.5 - height / 2;
  const cornerX = Math.abs(fromCenterX) - (width / 2 - radius);
  const cornerY = Math.abs(fromCenterY) - (height / 2 - radius);
  const signX = Math.sign(fromCenterX);
  const signY = Math.sign(fromCenterY);
  if (cornerX > 0 && cornerY > 0) {
    const length = Math.hypot(cornerX, cornerY);
    return {
      x: (signX * cornerX) / length,
      y: (signY * cornerY) / length,
      depth: radius - length,
    };
  }
  if (cornerX > cornerY) return { x: signX, y: 0, depth: radius - cornerX };
  return { x: 0, y: signY, depth: radius - cornerY };
}

function drawLens(width: number, height: number, cornerRadius: number): Lens | null {
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  const context = canvas.getContext("2d");
  if (!context) return null;
  const radius = Math.min(cornerRadius, width / 2, height / 2);
  const rim = Math.min(RIM_WIDTH, width / 2, height / 2);
  const image = context.createImageData(width, height);
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const normal = rimNormal(x, y, width, height, radius);
      const strength = (1 - Math.min(1, Math.max(0, normal.depth / rim))) ** 2;
      const pixel = (y * width + x) * 4;
      image.data[pixel] = NEUTRAL - 127 * normal.x * strength;
      image.data[pixel + 1] = NEUTRAL - 127 * normal.y * strength;
      image.data[pixel + 2] = NEUTRAL;
      image.data[pixel + 3] = 255;
    }
  }
  context.putImageData(image, 0, 0);
  return { width, height, map: canvas.toDataURL() };
}

export function Glass() {
  const layer = useRef<HTMLSpanElement>(null);
  const [lens, setLens] = useState<Lens | null>(null);
  const name = useId().replaceAll(":", "");

  useLayoutEffect(() => {
    const element = layer.current;
    if (!element) return;
    const measure = () => {
      const width = element.offsetWidth;
      const height = element.offsetHeight;
      if (width === 0 || height === 0) return;
      setLens((current) =>
        current?.width === width && current.height === height
          ? current
          : drawLens(
              width,
              height,
              Number.parseFloat(getComputedStyle(element).borderTopLeftRadius),
            ),
      );
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  const id = lens && `glass-${name}-${lens.width}x${lens.height}`;
  return (
    <>
      {lens && id && (
        <svg className="glass-lens" aria-hidden>
          <filter id={id} colorInterpolationFilters="sRGB">
            <feGaussianBlur in="SourceGraphic" stdDeviation={3} result="blurred" />
            <feImage
              href={lens.map}
              x={0}
              y={0}
              width={lens.width}
              height={lens.height}
              preserveAspectRatio="none"
              result="map"
            />
            <feDisplacementMap
              in="blurred"
              in2="map"
              scale={BEND}
              xChannelSelector="R"
              yChannelSelector="G"
            />
          </filter>
        </svg>
      )}
      <span
        ref={layer}
        className="glass"
        aria-hidden
        style={id ? { backdropFilter: `url(#${id}) saturate(1.7)` } : undefined}
      />
    </>
  );
}
