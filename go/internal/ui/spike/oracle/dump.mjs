#!/usr/bin/env node

import fs from "node:fs";
import http from "node:http";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, "..", "..", "..", "..", "..");
const golden = path.join(root, "spec", "golden");
const require = createRequire(path.join(root, ".tmp", "golden-tools", "package.json"));
const { chromium } = require("playwright-core");
const EPOCH = Date.parse("2026-12-01T12:00:00Z");

const [name, outFile] = process.argv.slice(2);
const state = JSON.parse(fs.readFileSync(path.join(golden, "states.json"), "utf8")).states.find(
  (s) => s.name === name,
);
if (!state) throw new Error(`no state ${name}`);

function readFixture(n) {
  const fixture = JSON.parse(fs.readFileSync(path.join(golden, "fixtures", `${n}.json`), "utf8"));
  const expand = (steps) =>
    (steps ?? []).flatMap((s) =>
      Array.isArray(s) ? [s] : expand(readFixture(s.$include.replace(/\.json$/, "")).messages),
    );
  if (fixture.messages) fixture.messages = expand(fixture.messages);
  if (fixture.replies)
    fixture.replies = Object.fromEntries(
      Object.entries(fixture.replies).map(([t, s]) => [t, expand(s)]),
    );
  return fixture;
}

const dist = path.join(root, "dist");
const server = http.createServer((req, res) => {
  const file = path.join(dist, decodeURIComponent(new URL(req.url, "http://x").pathname));
  if (!fs.existsSync(file) || fs.statSync(file).isDirectory()) return res.writeHead(404).end();
  const types = {
    ".html": "text/html",
    ".js": "text/javascript",
    ".css": "text/css",
    ".svg": "image/svg+xml",
    ".woff2": "font/woff2",
  };
  res.writeHead(200, { "content-type": types[path.extname(file)] ?? "application/octet-stream" });
  fs.createReadStream(file).pipe(res);
});
await new Promise((r) => server.listen(0, "127.0.0.1", r));
const port = server.address().port;
const wait = (ms) => new Promise((r) => setTimeout(r, ms));

const browser = await chromium.launch({
  headless: true,
  channel: "chromium",
  args: ["--force-device-scale-factor=2"],
});
const context = await browser.newContext({
  viewport: state.viewport ?? { width: 800, height: 600 },
  deviceScaleFactor: 2,
  locale: "en-US",
  timezoneId: "UTC",
  colorScheme: "light",
});
const page = await context.newPage();
const bridge = fs.readFileSync(path.join(golden, "fixtures", "bridge.js"), "utf8");
const config = { epoch: EPOCH, chat: state.fixture ? readFixture(state.fixture) : null, pr: null };
await page.addInitScript(`globalThis.__GOLDEN__ = ${JSON.stringify(config)};\n${bridge}`);
await page.clock.install({ time: EPOCH });
await page.clock.pauseAt(EPOCH);
await page.goto(
  `http://127.0.0.1:${port}/${state.page}/index.html${state.query ? `?${state.query}` : ""}`,
);
await wait(300);
const settle = async (ms = 0) => {
  for (let d = 0; d < ms; d += 50) {
    await page.clock.runFor(Math.min(50, ms - d));
    await wait(30);
  }
  for (let i = 0; i < 4; i++) {
    await wait(40);
    await page.clock.runFor(100);
  }
  await wait(200);
};
await settle();
for (const step of state.steps ?? []) {
  if (step.run !== undefined) await settle(step.run);
  else if (step.type !== undefined) {
    await page.keyboard.type(step.type);
    await settle();
  } else if (step.click !== undefined) {
    const box = await page
      .locator(step.click)
      .nth(step.nth ?? 0)
      .boundingBox();
    await page.mouse.click(Math.round(box.x + box.width / 2), Math.round(box.y + box.height / 2));
    await settle();
  } else throw new Error(`step ${JSON.stringify(step)} not supported`);
}
await page.evaluate(() => document.fonts.ready);
await wait(150);

const dump = await page.evaluate(() => {
  const PROPS = [
    "display",
    "position",
    "font-family",
    "font-size",
    "font-weight",
    "line-height",
    "letter-spacing",
    "color",
    "background-color",
    "background-image",
    "border-top-width",
    "border-top-color",
    "border-top-style",
    "border-radius",
    "box-shadow",
    "opacity",
    "padding",
    "margin",
    "width",
    "height",
    "flex",
    "gap",
    "align-items",
    "justify-content",
    "text-align",
    "white-space",
    "overflow",
    "transform",
    "fill",
    "stroke",
    "stroke-width",
    "z-index",
    "visibility",
    "outline-style",
    "font-variant-numeric",
    "font-feature-settings",
    "text-overflow",
    "filter",
    "backdrop-filter",
    "mix-blend-mode",
  ];
  const rect = (r) => [r.x, r.y, r.width, r.height];
  const walk = (node) => {
    if (node.nodeType === Node.TEXT_NODE) {
      if (!node.textContent.trim()) return null;
      const range = document.createRange();
      range.selectNodeContents(node);
      return { text: node.textContent, lines: [...range.getClientRects()].map(rect) };
    }
    if (node.nodeType !== Node.ELEMENT_NODE) return null;
    const cs = getComputedStyle(node);
    const style = {};
    for (const p of PROPS) style[p] = cs.getPropertyValue(p);
    const out = {
      tag: node.tagName.toLowerCase(),
      cls: node.getAttribute("class") ?? "",
      box: rect(node.getBoundingClientRect()),
      style,
    };
    if (node instanceof SVGElement) {
      for (const a of [
        "d",
        "viewBox",
        "cx",
        "cy",
        "r",
        "x",
        "y",
        "width",
        "height",
        "rx",
        "ry",
        "points",
        "x1",
        "y1",
        "x2",
        "y2",
        "fill",
        "stroke",
        "stroke-width",
        "transform",
        "stroke-dasharray",
        "stroke-dashoffset",
        "stroke-linecap",
        "stroke-linejoin",
      ]) {
        if (node.hasAttribute(a)) {
          out.attrs = out.attrs ?? {};
          out.attrs[a] = node.getAttribute(a);
        }
      }
    }
    const kids = [...node.childNodes].map(walk).filter(Boolean);
    if (kids.length) out.children = kids;
    return out;
  };
  return {
    vars: Object.fromEntries(
      [
        "--bg",
        "--fg",
        "--line",
        "--hover",
        "--well",
        "--muted",
        "--faint",
        "--claude",
        "--mine",
      ].map((v) => [v, getComputedStyle(document.documentElement).getPropertyValue(v)]),
    ),
    root: walk(document.body),
  };
});
fs.writeFileSync(outFile, JSON.stringify(dump, null, 1));
await browser.close();
server.close();
