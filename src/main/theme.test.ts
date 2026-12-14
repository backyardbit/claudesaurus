import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { expect, test } from "vitest";
import {
  hexColor,
  isDarkBackground,
  loadCachedTheme,
  parseRexPlistXml,
  parseRexThemeFile,
  parseThemeEnv,
  readRexSelection,
  resolveInitialTheme,
  rexSetThemeArgs,
  saveCachedTheme,
  selectionFrom,
  type TerminalTheme,
  THEME_ENV,
  themeFromEngineColors,
} from "./theme";

const TOKYO_NIGHT: TerminalTheme = {
  background: [26, 27, 38],
  foreground: [192, 202, 245],
  ansi: [
    [21, 22, 30],
    [247, 118, 142],
    [158, 206, 106],
    [224, 175, 104],
    [122, 162, 247],
    null,
    null,
    null,
    null,
    null,
    null,
    null,
    null,
    null,
    null,
    null,
  ],
};

const TOKYO_NIGHT_DAY: TerminalTheme = {
  background: [225, 226, 231],
  foreground: [55, 96, 191],
  ansi: [
    [233, 233, 237],
    [245, 42, 101],
    [88, 117, 57],
    [140, 108, 62],
    [46, 125, 233],
    null,
    null,
    null,
    null,
    null,
    null,
    null,
    null,
    null,
    null,
    null,
  ],
};

test("converts Pixel engine colors to a terminal theme and skips incomplete colors", () => {
  expect(
    themeFromEngineColors({ background: null, foreground: [192, 202, 245, 255], palette: [] }),
  ).toBeNull();
  expect(
    themeFromEngineColors({
      background: [26, 27, 38, 255],
      foreground: [192, 202, 245, 255],
      palette: [
        [21, 22, 30, 255],
        [247, 118, 142, 255],
        [158, 206, 106, 255],
        [224, 175, 104, 255],
        [122, 162, 247, 255],
      ],
    }),
  ).toEqual(TOKYO_NIGHT);
});

test("formats hex colors, scheme detection, and Rex set_theme arguments", () => {
  expect(hexColor([26, 27, 38])).toBe("#1a1b26");
  expect(isDarkBackground([26, 27, 38])).toBe(true);
  expect(isDarkBackground([225, 226, 231])).toBe(false);
  expect(rexSetThemeArgs(TOKYO_NIGHT)).toEqual({
    background: "#1a1b26",
    foreground: "#c0caf5",
    palette: ["0=#15161e", "1=#f7768e", "2=#9ece6a", "3=#e0af68", "4=#7aa2f7"],
    scheme: "dark",
  });
  expect(rexSetThemeArgs(TOKYO_NIGHT_DAY).scheme).toBe("light");
});

test("parses CLAUDESAURUS_THEME env values and rejects malformed input", () => {
  expect(parseThemeEnv(JSON.stringify(TOKYO_NIGHT))).toEqual(TOKYO_NIGHT);
  expect(parseThemeEnv("not-json")).toBeNull();
  expect(parseThemeEnv("{}")).toBeNull();
  expect(parseThemeEnv(undefined)).toBeNull();
});

test("parses Ghostty-style Rex theme files", () => {
  const file = [
    "palette = 0=#15161e",
    "palette = 1=#f7768e",
    "palette = 2=#9ece6a",
    "palette = 3=#e0af68",
    "palette = 4=#7aa2f7",
    "background = #1a1b26",
    "foreground = #c0caf5",
  ].join("\n");
  expect(parseRexThemeFile(file)).toEqual(TOKYO_NIGHT);
  expect(parseRexThemeFile("background = #1a1b26")).toBeNull();
  expect(parseRexThemeFile(`${file}\nselection-background = #283457`)?.selection).toEqual([
    40, 52, 87,
  ]);
});

test("takes the selection colour from the Rex theme with the terminal's colours", () => {
  const night = { ...TOKYO_NIGHT, selection: [40, 52, 87] };
  expect(selectionFrom(TOKYO_NIGHT, [TOKYO_NIGHT_DAY, night])).toEqual([40, 52, 87]);
  expect(selectionFrom(TOKYO_NIGHT_DAY, [TOKYO_NIGHT_DAY, night])).toBeNull();

  const config = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-theme-"));
  fs.mkdirSync(path.join(config, "rex", "themes"), { recursive: true });
  fs.writeFileSync(
    path.join(config, "rex", "themes", "Tokyo Night"),
    "background = #1a1b26\nforeground = #c0caf5\nselection-background = #283457\n",
  );
  const options = { platform: "linux" as const, env: { XDG_CONFIG_HOME: config } };
  expect(readRexSelection(TOKYO_NIGHT, options)).toEqual([40, 52, 87]);
  expect(readRexSelection(TOKYO_NIGHT_DAY, options)).toBeNull();
});

test("parses Rex preferences plist XML for dark, light, and system appearance", () => {
  const customThemes = [
    {
      id: "custom-dark",
      name: "Tokyo Night",
      palette: {
        background: { red: 26 / 255, green: 27 / 255, blue: 38 / 255 },
        foreground: { red: 192 / 255, green: 202 / 255, blue: 245 / 255 },
        ansi: [
          { red: 21 / 255, green: 22 / 255, blue: 30 / 255 },
          { red: 247 / 255, green: 118 / 255, blue: 142 / 255 },
          { red: 158 / 255, green: 206 / 255, blue: 106 / 255 },
          { red: 224 / 255, green: 175 / 255, blue: 104 / 255 },
          { red: 122 / 255, green: 162 / 255, blue: 247 / 255 },
        ],
        selectionBackground: { red: 40 / 255, green: 52 / 255, blue: 87 / 255 },
      },
    },
    {
      id: "custom-light",
      name: "Tokyo Night Day",
      palette: {
        background: { red: 225 / 255, green: 226 / 255, blue: 231 / 255 },
        foreground: { red: 55 / 255, green: 96 / 255, blue: 191 / 255 },
        ansi: [
          { red: 233 / 255, green: 233 / 255, blue: 237 / 255 },
          { red: 245 / 255, green: 42 / 255, blue: 101 / 255 },
          { red: 88 / 255, green: 117 / 255, blue: 57 / 255 },
          { red: 140 / 255, green: 108 / 255, blue: 62 / 255 },
          { red: 46 / 255, green: 125 / 255, blue: 233 / 255 },
        ],
      },
    },
  ];
  const encoded = Buffer.from(JSON.stringify(customThemes), "utf8").toString("base64");
  const makeXml = (appearance: string) =>
    `<plist><dict>
      <key>Workspace.appearance</key><string>${appearance}</string>
      <key>Workspace.darkThemeID</key><string>custom-dark</string>
      <key>Workspace.lightThemeID</key><string>custom-light</string>
      <key>Workspace.customThemes</key><data>${encoded}</data>
    </dict></plist>`;

  const night = { ...TOKYO_NIGHT, selection: [40, 52, 87] };
  expect(parseRexPlistXml(makeXml("system"), true)).toEqual({
    theme: night,
    themeId: "custom-dark",
    dark: true,
  });
  expect(parseRexPlistXml(makeXml("system"), false)).toEqual({
    theme: TOKYO_NIGHT_DAY,
    themeId: "custom-light",
    dark: false,
  });
  expect(parseRexPlistXml(makeXml("dark"), false)).toEqual({
    theme: night,
    themeId: "custom-dark",
    dark: true,
  });
  expect(parseRexPlistXml(makeXml("light"), true)).toEqual({
    theme: TOKYO_NIGHT_DAY,
    themeId: "custom-light",
    dark: false,
  });
});

test("caches dark and light themes separately and resolves them by scheme", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-theme-"));
  const file = path.join(dir, "theme.json");
  saveCachedTheme(TOKYO_NIGHT_DAY, file);
  expect(loadCachedTheme(true, file)).toBeNull();
  expect(loadCachedTheme(false, file)).toEqual(TOKYO_NIGHT_DAY);
  saveCachedTheme(TOKYO_NIGHT, file);
  expect(loadCachedTheme(true, file)).toEqual(TOKYO_NIGHT);
  expect(loadCachedTheme(false, file)).toEqual(TOKYO_NIGHT_DAY);
});

test("resolves initial theme in priority order: engine colors, env, Rex config, cache, dark fallback", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-theme-"));
  const cacheFile = path.join(dir, "theme.json");
  saveCachedTheme(TOKYO_NIGHT_DAY, cacheFile);

  const engineColors = {
    background: [26, 27, 38, 255],
    foreground: [192, 202, 245, 255],
    palette: TOKYO_NIGHT.ansi.map((c) => (c ? [...c, 255] : null)),
  };

  expect(
    resolveInitialTheme({
      engineColors,
      inRex: true,
      shouldUseDarkColors: false,
      env: { [THEME_ENV]: JSON.stringify(TOKYO_NIGHT_DAY) },
      cacheFile,
      readRexConfig: () => ({ theme: TOKYO_NIGHT_DAY, dark: false }),
    }),
  ).toEqual(TOKYO_NIGHT);

  expect(
    resolveInitialTheme({
      engineColors: { background: null, foreground: null, palette: [] },
      inRex: true,
      shouldUseDarkColors: true,
      env: { [THEME_ENV]: JSON.stringify(TOKYO_NIGHT) },
      cacheFile,
      readRexConfig: () => ({ theme: TOKYO_NIGHT_DAY, dark: false }),
    }),
  ).toEqual(TOKYO_NIGHT);

  expect(
    resolveInitialTheme({
      engineColors: { background: null, foreground: null, palette: [] },
      inRex: true,
      shouldUseDarkColors: true,
      env: {},
      cacheFile,
      readRexConfig: () => ({ theme: TOKYO_NIGHT, dark: true }),
    }),
  ).toEqual(TOKYO_NIGHT);

  expect(
    resolveInitialTheme({
      engineColors: { background: null, foreground: null, palette: [] },
      inRex: true,
      shouldUseDarkColors: false,
      env: {},
      cacheFile,
      readRexConfig: () => ({ theme: null, dark: false }),
    }),
  ).toEqual(TOKYO_NIGHT_DAY);

  const emptyCache = path.join(dir, "missing.json");
  const fallback = resolveInitialTheme({
    engineColors: { background: null, foreground: null, palette: [] },
    inRex: true,
    shouldUseDarkColors: true,
    env: {},
    cacheFile: emptyCache,
    readRexConfig: () => ({ theme: null, dark: true }),
  });
  expect(fallback && isDarkBackground(fallback.background)).toBe(true);
});
