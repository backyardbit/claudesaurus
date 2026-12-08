type TerminalTheme = { background: number[]; foreground: number[]; ansi: (number[] | null)[] };

declare global {
  interface Window {
    pixel?: {
      theme(): TerminalTheme | null;
      onTheme(subscriber: (theme: TerminalTheme) => void): () => void;
    };
  }
}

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
  }
  const [r = 0, g = 0, b = 0] = theme.background;
  dataset.scheme = (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255 < 0.5 ? "dark" : "light";
}

export function followTerminalTheme() {
  const pixel = window.pixel;
  if (!pixel) {
    if (new URLSearchParams(location.search).has("dark")) {
      apply({ background: [25, 23, 36], foreground: [224, 222, 244], ansi: [] });
    }
    return;
  }
  const theme = pixel.theme();
  if (theme) apply(theme);
  pixel.onTheme(apply);
}
