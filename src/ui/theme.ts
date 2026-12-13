import { PrThemeEventSchema, TerminalThemeSchema } from "../shared/prFrame";

export type TerminalTheme = {
  background: number[];
  foreground: number[];
  ansi: (number[] | null)[];
};

declare global {
  interface Window {
    rexTheme?: {
      theme(): TerminalTheme | null;
      onTheme(subscriber: (theme: TerminalTheme) => void): () => void;
    };
  }
}

const DARK_FALLBACK: TerminalTheme = {
  background: [25, 23, 36],
  foreground: [224, 222, 244],
  ansi: [],
};

const css = ([r = 0, g = 0, b = 0]: number[]) => `rgb(${r} ${g} ${b})`;
const ANSI: [number, string][] = [
  [1, "--red"],
  [2, "--green"],
  [3, "--yellow"],
  [4, "--blue"],
];

function apply(theme: TerminalTheme) {
  const { style, dataset } = document.documentElement;
  style.setProperty("--bg", css(theme.background));
  style.setProperty("--fg", css(theme.foreground));
  for (const [i, variable] of ANSI) {
    const color = theme.ansi[i];
    if (color) style.setProperty(variable, css(color));
    else style.removeProperty(variable);
  }
  const [r = 0, g = 0, b = 0] = theme.background;
  const scheme = (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255 < 0.5 ? "dark" : "light";
  dataset.scheme = scheme;
  style.colorScheme = scheme;
}

export function encodeThemeParam(theme: TerminalTheme): string {
  return JSON.stringify(theme);
}

function parseThemeParam(raw: string | null): TerminalTheme | null {
  if (!raw) return null;
  try {
    const parsed = TerminalThemeSchema.safeParse(JSON.parse(raw));
    return parsed.success ? parsed.data : null;
  } catch {
    return null;
  }
}

function urlTheme(): TerminalTheme | null {
  const params = new URLSearchParams(location.search);
  const fromUrl = parseThemeParam(params.get("theme"));
  if (fromUrl) return fromUrl;
  return params.has("dark") ? DARK_FALLBACK : null;
}

export function currentTerminalTheme(): TerminalTheme | null {
  return window.rexTheme?.theme() ?? urlTheme();
}

export function onTerminalTheme(listener: (theme: TerminalTheme) => void): () => void {
  return window.rexTheme ? window.rexTheme.onTheme(listener) : () => {};
}

export function followTerminalTheme() {
  const fromUrl = urlTheme();
  if (fromUrl) apply(fromUrl);
  const rexTheme = window.rexTheme;
  if (!rexTheme) {
    if (window !== window.top) {
      window.addEventListener("message", (event) => {
        if (event.source !== window.parent) return;
        const parsed = PrThemeEventSchema.safeParse(event.data);
        if (parsed.success) apply(parsed.data.theme);
      });
    }
    return;
  }
  const theme = rexTheme.theme();
  if (theme) apply(theme);
  rexTheme.onTheme(apply);
}
