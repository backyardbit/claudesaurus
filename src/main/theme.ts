import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { z } from "zod";
import { TerminalThemeSchema } from "../shared/prFrame";
import { statePath, writeAtomic } from "./util";

export type TerminalTheme = z.infer<typeof TerminalThemeSchema>;

export type EngineColors = {
  background: number[] | null;
  foreground: number[] | null;
  palette: (number[] | null)[];
};

export const THEME_ENV = "CLAUDESAURUS_THEME";

const DARK_FALLBACK: TerminalTheme = {
  background: [25, 23, 36],
  foreground: [224, 222, 244],
  ansi: [],
};

const CachedThemesSchema = z.object({
  last: TerminalThemeSchema.nullable().default(null),
  dark: TerminalThemeSchema.nullable().default(null),
  light: TerminalThemeSchema.nullable().default(null),
});

type CachedThemes = z.infer<typeof CachedThemesSchema>;

const RexColorSchema = z.object({
  red: z.number(),
  green: z.number(),
  blue: z.number(),
});

const RexCustomThemeSchema = z.object({
  id: z.string().optional(),
  name: z.string().optional(),
  palette: z.object({
    background: RexColorSchema,
    foreground: RexColorSchema,
    ansi: z.array(RexColorSchema).default([]),
    selectionBackground: RexColorSchema.nullish(),
  }),
});

const RexCustomThemesSchema = z.array(RexCustomThemeSchema);

const clampByte = (value: number) => Math.max(0, Math.min(255, Math.round(value)));

const rgb = (channels: number[]) => [
  clampByte(channels[0] ?? 0),
  clampByte(channels[1] ?? 0),
  clampByte(channels[2] ?? 0),
];

export function hexColor(channels: number[]): string {
  const [r = 0, g = 0, b = 0] = rgb(channels);
  return `#${[r, g, b].map((c) => c.toString(16).padStart(2, "0")).join("")}`;
}

export function isDarkBackground(channels: number[]): boolean {
  const [r = 0, g = 0, b = 0] = rgb(channels);
  return (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255 < 0.5;
}

export function themeFromEngineColors(
  colors: EngineColors | null | undefined,
): TerminalTheme | null {
  if (!colors?.background || !colors.foreground) return null;
  return {
    background: rgb(colors.background),
    foreground: rgb(colors.foreground),
    ansi: Array.from({ length: 16 }, (_, index) => {
      const entry = colors.palette[index];
      return entry ? rgb(entry) : null;
    }),
  };
}

export function rexSetThemeArgs(theme: TerminalTheme) {
  return {
    background: hexColor(theme.background),
    foreground: hexColor(theme.foreground),
    palette: theme.ansi.flatMap((entry, index) => (entry ? [`${index}=${hexColor(entry)}`] : [])),
    scheme: isDarkBackground(theme.background) ? "dark" : "light",
  };
}

export function parseThemeEnv(raw: string | undefined): TerminalTheme | null {
  if (!raw) return null;
  try {
    const parsed = TerminalThemeSchema.safeParse(JSON.parse(raw));
    return parsed.success ? parsed.data : null;
  } catch {
    return null;
  }
}

function parseHexRgb(raw: string): number[] | null {
  const match = /^#?([0-9a-f]{6})$/i.exec(raw.trim());
  if (!match?.[1]) return null;
  const value = Number.parseInt(match[1], 16);
  return [(value >> 16) & 255, (value >> 8) & 255, value & 255];
}

export function parseRexThemeFile(content: string): TerminalTheme | null {
  let background: number[] | null = null;
  let foreground: number[] | null = null;
  let selection: number[] | null = null;
  const ansi: (number[] | null)[] = Array.from({ length: 16 }, () => null);
  for (const rawLine of content.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line || line.startsWith("#")) continue;
    const eq = line.indexOf("=");
    if (eq === -1) continue;
    const key = line.slice(0, eq).trim();
    const value = line.slice(eq + 1).trim();
    if (key === "background") background = parseHexRgb(value);
    else if (key === "foreground") foreground = parseHexRgb(value);
    else if (key === "selection-background") selection = parseHexRgb(value);
    else if (key === "palette") {
      const pair = /^(\d+)\s*=\s*(.+)$/.exec(value);
      if (!pair?.[1] || !pair[2]) continue;
      const index = Number(pair[1]);
      if (index >= 0 && index < 16) ansi[index] = parseHexRgb(pair[2]);
    }
  }
  if (!background || !foreground) return null;
  return selection ? { background, foreground, ansi, selection } : { background, foreground, ansi };
}

function plistString(xml: string, key: string): string | null {
  const escaped = key.replaceAll(".", "\\.");
  const match = new RegExp(`<key>${escaped}</key>\\s*<string>([^<]*)</string>`).exec(xml);
  return match?.[1] ?? null;
}

function plistData(xml: string, key: string): string | null {
  const escaped = key.replaceAll(".", "\\.");
  const match = new RegExp(`<key>${escaped}</key>\\s*<data>([\\s\\S]*?)</data>`).exec(xml);
  if (!match?.[1]) return null;
  return Buffer.from(match[1].replace(/\s+/g, ""), "base64").toString("utf8");
}

const floatColorToRgb = (color: z.infer<typeof RexColorSchema>) => [
  clampByte(color.red * 255),
  clampByte(color.green * 255),
  clampByte(color.blue * 255),
];

export type RexPlistTheme = {
  theme: TerminalTheme | null;
  themeId: string | null;
  dark: boolean;
};

export type RexConfigTheme = {
  theme: TerminalTheme | null;
  dark: boolean;
};

type RexCustomTheme = { id?: string; name?: string; theme: TerminalTheme };

export function parseRexCustomThemes(xml: string): RexCustomTheme[] {
  const customData = plistData(xml, "Workspace.customThemes");
  if (!customData) return [];
  try {
    const parsed = RexCustomThemesSchema.safeParse(JSON.parse(customData));
    if (!parsed.success) return [];
    return parsed.data.map(({ id, name, palette }) => ({
      id,
      name,
      theme: {
        background: floatColorToRgb(palette.background),
        foreground: floatColorToRgb(palette.foreground),
        ansi: Array.from({ length: 16 }, (_, index) => {
          const entry = palette.ansi[index];
          return entry ? floatColorToRgb(entry) : null;
        }),
        ...(palette.selectionBackground && {
          selection: floatColorToRgb(palette.selectionBackground),
        }),
      },
    }));
  } catch {
    return [];
  }
}

export function parseRexPlistXml(xml: string, shouldUseDarkColors: boolean): RexPlistTheme {
  const appearance = plistString(xml, "Workspace.appearance");
  const dark = appearance === "dark" ? true : appearance === "light" ? false : shouldUseDarkColors;
  const themeId =
    plistString(xml, dark ? "Workspace.darkThemeID" : "Workspace.lightThemeID") ??
    plistString(xml, "Workspace.themeID");
  const matched = themeId
    ? parseRexCustomThemes(xml).find((entry) => entry.id === themeId || entry.name === themeId)
    : undefined;
  return { theme: matched?.theme ?? null, themeId, dark };
}

const sameColor = (a: number[], b: number[]) => a.join() === b.join();

export function selectionFrom(theme: TerminalTheme, known: TerminalTheme[]): number[] | null {
  const match = known.find(
    (entry) =>
      entry.selection &&
      sameColor(entry.background, theme.background) &&
      sameColor(entry.foreground, theme.foreground),
  );
  return match?.selection ?? null;
}

function rexConfigDir(env: NodeJS.ProcessEnv = process.env): string {
  const xdg = env.XDG_CONFIG_HOME;
  return path.join(xdg || path.join(os.homedir(), ".config"), "rex");
}

function readRexPlistXml(plistPath?: string): string | null {
  const plist =
    plistPath ?? path.join(os.homedir(), "Library", "Preferences", "com.superlogical.rex.plist");
  if (!fs.existsSync(plist)) return null;
  try {
    return execFileSync("plutil", ["-convert", "xml1", "-o", "-", plist], {
      encoding: "utf8",
      timeout: 500,
      stdio: ["ignore", "pipe", "ignore"],
    });
  } catch {
    return null;
  }
}

function readRexThemeFiles(env: NodeJS.ProcessEnv = process.env): TerminalTheme[] {
  const dir = path.join(rexConfigDir(env), "themes");
  try {
    return fs.readdirSync(dir).flatMap((name) => readRexThemeFileByName(name, env) ?? []);
  } catch {
    return [];
  }
}

export function readRexSelection(
  theme: TerminalTheme,
  options: { platform?: NodeJS.Platform; plistPath?: string; env?: NodeJS.ProcessEnv } = {},
): number[] | null {
  const xml =
    (options.platform ?? process.platform) === "darwin" ? readRexPlistXml(options.plistPath) : null;
  const custom = xml ? parseRexCustomThemes(xml).map((entry) => entry.theme) : [];
  return selectionFrom(theme, [...custom, ...readRexThemeFiles(options.env)]);
}

function readRexThemeFileByName(name: string, env: NodeJS.ProcessEnv = process.env) {
  if (!name || name.includes("/") || name.includes("\\") || name.includes("..")) return null;
  try {
    const content = fs.readFileSync(path.join(rexConfigDir(env), "themes", name), "utf8");
    return parseRexThemeFile(content);
  } catch {
    return null;
  }
}

export function readRexConfigTheme(options: {
  shouldUseDarkColors: boolean;
  platform?: NodeJS.Platform;
  plistPath?: string;
  env?: NodeJS.ProcessEnv;
}): RexConfigTheme {
  const platform = options.platform ?? process.platform;
  if (platform !== "darwin") return { theme: null, dark: options.shouldUseDarkColors };
  const xml = readRexPlistXml(options.plistPath);
  if (!xml) return { theme: null, dark: options.shouldUseDarkColors };
  const parsed = parseRexPlistXml(xml, options.shouldUseDarkColors);
  if (parsed.theme) return { theme: parsed.theme, dark: parsed.dark };
  if (parsed.themeId) {
    const fromFile = readRexThemeFileByName(parsed.themeId, options.env);
    if (fromFile) return { theme: fromFile, dark: parsed.dark };
  }
  return { theme: null, dark: parsed.dark };
}

const defaultCacheFile = (env: NodeJS.ProcessEnv = process.env) => statePath(["theme.json"], env);

function readCache(file: string): CachedThemes {
  try {
    const parsed = CachedThemesSchema.safeParse(JSON.parse(fs.readFileSync(file, "utf8")));
    return parsed.success ? parsed.data : { last: null, dark: null, light: null };
  } catch {
    return { last: null, dark: null, light: null };
  }
}

export function loadCachedTheme(dark: boolean, file = defaultCacheFile()): TerminalTheme | null {
  const cached = readCache(file);
  return dark ? cached.dark : cached.light;
}

export function saveCachedTheme(theme: TerminalTheme, file = defaultCacheFile()) {
  try {
    const previous = readCache(file);
    const dark = isDarkBackground(theme.background);
    const next: CachedThemes = {
      last: theme,
      dark: dark ? theme : previous.dark,
      light: dark ? previous.light : theme,
    };
    if (JSON.stringify(previous) === JSON.stringify(next)) return;
    writeAtomic(file, `${JSON.stringify(next)}\n`);
  } catch {}
}

export function resolveInitialTheme(options: {
  engineColors: EngineColors | null | undefined;
  inRex: boolean;
  shouldUseDarkColors: boolean;
  env?: NodeJS.ProcessEnv;
  cacheFile?: string;
  readRexConfig?: (dark: boolean) => { theme: TerminalTheme | null; dark: boolean };
}): TerminalTheme | null {
  const fromEngine = themeFromEngineColors(options.engineColors);
  if (fromEngine) return fromEngine;
  const env = options.env ?? process.env;
  const fromEnv = parseThemeEnv(env[THEME_ENV]);
  if (fromEnv) return fromEnv;
  let dark = options.shouldUseDarkColors;
  if (options.inRex) {
    const rex = options.readRexConfig
      ? options.readRexConfig(dark)
      : readRexConfigTheme({ shouldUseDarkColors: dark, env });
    dark = rex.dark;
    if (rex.theme) return rex.theme;
  }
  const fromCache = loadCachedTheme(dark, options.cacheFile ?? defaultCacheFile(env));
  if (fromCache) return fromCache;
  return dark ? DARK_FALLBACK : null;
}
