import fs from "node:fs";
import { createRequire } from "node:module";

const out = process.argv[2];
fs.mkdirSync(out, { recursive: true });
const require = createRequire(import.meta.url);
const { chromium } = require("playwright-core");
const woff2 = require("wawoff2");
let css = "";
for (const [family, style] of [
  ["inter", "normal"],
  ["inter", "italic"],
  ["jetbrains-mono", "normal"],
]) {
  const file = `${family}-latin-wght-${style}`;
  const bytes = fs.readFileSync(
    require.resolve(`@fontsource-variable/${family}/files/${file}.woff2`),
  );
  fs.writeFileSync(`${out}/${file}.ttf`, await woff2.decompress(bytes));
  css += `@font-face{font-family:${family};font-style:${style};font-weight:100 900;src:url(data:font/woff2;base64,${bytes.toString("base64")})}`;
}
const rows = [
  ["body", [{ text: "Hello, Chromium! A quick office visit." }]],
  ["small", [{ text: "13px small text and AV kerning" }], 13],
  ["heading", [{ text: "Review changes" }], 19, 600],
  ["code", [{ text: "if err != nil { return 42 }" }], 14, 400, "jetbrains-mono"],
  ["mono", [{ text: "const sum = (x, y) => x + y" }], 13, 500, "jetbrains-mono"],
  [
    "mixed",
    [
      { text: "Regular " },
      { text: "bold", bold: true },
      { text: " and " },
      { text: "italic", italic: true },
      { text: "." },
    ],
  ],
  [
    "emoji",
    [
      { text: "Hello " },
      { text: "😀", emoji: true },
      { text: " world " },
      { text: "🚀", emoji: true },
    ],
  ],
  [
    "wrap",
    [
      {
        text: "A long line of text that wraps naturally across several words inside the chat pane.",
      },
    ],
  ],
  ["digits", [{ text: "0123456789 !?.,:; () [] + / # % $" }]],
].map(([id, runs, size = 15, weight = 400, family = "inter"]) => ({
  id,
  size,
  weight,
  family,
  runs,
}));
function markup({ text, bold, italic }) {
  if (bold) return `<b>${text}</b>`;
  if (italic) return `<i>${text}</i>`;
  return text;
}
fs.writeFileSync(`${out}/rows.json`, JSON.stringify(rows));
const browser = await chromium.launch({
  headless: true,
  channel: "chromium",
  args: ["--force-device-scale-factor=2"],
});
try {
  console.log(browser.version());
  const page = await browser.newPage({
    viewport: { width: 800, height: 600 },
    deviceScaleFactor: 2,
  });
  for (const zoom of [1, 0.466])
    for (const dark of [false, true]) {
      const name = `${out}/${zoom}${dark ? "-dark" : "-light"}`;
      const html =
        `<!doctype html><style>${css}
    body{margin:0;background:${dark ? "#181818" : "#fff"};color:${dark ? "#eee" : "#222"};-webkit-font-smoothing:antialiased}
    div{position:absolute;left:12px;width:360px;zoom:${zoom}}
    </style>` +
        rows
          .map(
            ({ id, runs, size, weight, family }, i) =>
              `<div id="${id}" style="top:${i * 60}px;font:${weight} ${size}px/28px ${family}">${runs.map(markup).join("")}</div>`,
          )
          .join("");
      fs.writeFileSync(`${name}.html`, html);
      await page.setContent(html);
      await page.evaluate(() => document.fonts.ready);
      await page.screenshot({ path: `${name}.png` });
    }
} finally {
  await browser.close();
}
