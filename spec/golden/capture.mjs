#!/usr/bin/env node

import { execFileSync, spawnSync } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, "..", "..");
const PLAYWRIGHT = "playwright-core@1.66.0";
const TOOLS = path.join(root, ".tmp", "golden-tools");
const EPOCH = Date.parse("2026-12-01T12:00:00Z");
const VIEWPORT = { width: 800, height: 600 };
const SCALE = 2;

const argv = process.argv.slice(2);
const flag = (name) => argv.includes(name);
const option = (name) => {
  const i = argv.indexOf(name);
  return i === -1 ? null : (argv[i + 1] ?? null);
};

const states = JSON.parse(fs.readFileSync(path.join(here, "states.json"), "utf8")).states;
const only = option("--only")?.split(",") ?? null;
const chosen = only ? states.filter((s) => only.includes(s.name)) : states;
if (only && chosen.length !== only.length) {
  const known = new Set(states.map((s) => s.name));
  throw new Error(`No such state: ${only.filter((n) => !known.has(n)).join(", ")}`);
}

if (flag("--list")) {
  for (const s of states) console.log(`${s.name.padEnd(28)} ${s.description}`);
  process.exit(0);
}

function readFixture(name) {
  const file = path.join(here, "fixtures", `${name}.json`);
  const fixture = JSON.parse(fs.readFileSync(file, "utf8"));
  const expand = (steps) =>
    (steps ?? []).flatMap((step) =>
      Array.isArray(step)
        ? [step]
        : expand(readFixture(step.$include.replace(/\.json$/, "")).messages),
    );
  if (fixture.messages) fixture.messages = expand(fixture.messages);
  if (fixture.replies) {
    fixture.replies = Object.fromEntries(
      Object.entries(fixture.replies).map(([type, steps]) => [type, expand(steps)]),
    );
  }
  return fixture;
}

function loadPlaywright() {
  const require = createRequire(path.join(TOOLS, "package.json"));
  try {
    return require("playwright-core");
  } catch {
    fs.mkdirSync(TOOLS, { recursive: true });
    if (!fs.existsSync(path.join(TOOLS, "package.json"))) {
      fs.writeFileSync(path.join(TOOLS, "package.json"), '{"private":true}\n');
    }
    execFileSync("npm", ["install", "--no-audit", "--no-fund", PLAYWRIGHT], {
      cwd: TOOLS,
      stdio: "inherit",
    });
    return require("playwright-core");
  }
}

// The goldens are drawn as the app draws its page: Playwright's full Chromium (new headless, GPU
// raster) on a screen that really is 2x, as Electron's and CEF's off-screen rendering are. The
// default headless shell instead emulates 2x on a 1x screen and rasterizes on the CPU, which puts
// text 1 device pixel off and blurs shadows differently.
const LAUNCH = {
  headless: true,
  channel: "chromium",
  args: [`--force-device-scale-factor=${SCALE}`],
};

function ensureBrowser() {
  const cli = path.join(TOOLS, "node_modules", "playwright-core", "cli.js");
  execFileSync(process.execPath, [cli, "install", "chromium"], { stdio: "inherit" });
}

const TYPES = {
  ".html": "text/html",
  ".js": "text/javascript",
  ".mjs": "text/javascript",
  ".css": "text/css",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".json": "application/json",
  ".wasm": "application/wasm",
  ".woff": "font/woff",
  ".woff2": "font/woff2",
  ".ttf": "font/ttf",
};

function serve(dist) {
  const server = http.createServer((request, response) => {
    const url = new URL(request.url ?? "/", "http://golden");
    const file = path.join(dist, decodeURIComponent(url.pathname));
    if (!file.startsWith(dist) || !fs.existsSync(file) || fs.statSync(file).isDirectory()) {
      response.writeHead(404).end();
      return;
    }
    response.writeHead(200, {
      "content-type": TYPES[path.extname(file)] ?? "application/octet-stream",
    });
    fs.createReadStream(file).pipe(response);
  });
  return new Promise((resolve) =>
    server.listen(0, "127.0.0.1", () => resolve({ server, port: server.address().port })),
  );
}

const realWait = (ms) => new Promise((r) => setTimeout(r, ms));

// What the chat's scroller shows: its position and the size of what it scrolls.
const SCROLL_STATE = `(() => {
  const s = document.querySelector(".scroller");
  return s ? [s.scrollTop, s.scrollHeight, s.clientHeight].join(",") : "";
})()`;

// Runs the fake clock in steps of 50 ms with a real frame (30 ms) after each, so the page renders
// what each step delivered before the next arrives. Run in one go, a fixture's messages all land
// before the page has rendered and scrolled for the first of them, and where the chat ends up
// depends on how the browser's real frames fell between them.
async function runClock(page, ms) {
  for (let done = 0; done < ms; ) {
    const step = Math.min(50, ms - done);
    await page.clock.runFor(step);
    done += step;
    await realWait(30);
  }
}

async function settle(page, ms = 0) {
  if (ms > 0) await runClock(page, ms);
  for (let i = 0; i < 4; i++) {
    await realWait(40);
    await page.clock.runFor(100);
  }
  await realWait(60);
  // Then wait, in real time only, until the chat's scroll position has stopped moving: content
  // that resizes after a click (the side panel narrowing the chat, frames reporting their height)
  // moves it on its own schedule. Three equal samples 50 ms apart, at most 3 s.
  let last = null;
  let same = 0;
  for (let i = 0; i < 60 && same < 3; i++) {
    const now = await page.evaluate(SCROLL_STATE);
    same = now === last ? same + 1 : 0;
    last = now;
    if (same < 3) await realWait(50);
  }
}

function locate(page, step) {
  const scope = step.frame ? page.frameLocator(step.frame) : page;
  let target = scope.locator(step.click ?? step.hover ?? step.scrollIntoView ?? step.waitFor);
  if (step.hasText) target = target.filter({ hasText: step.hasText });
  return target.nth(step.nth ?? 0);
}

async function center(page, step) {
  const target = locate(page, step);
  await target.scrollIntoViewIfNeeded({ timeout: 10_000 });
  await settle(page);
  step.scrollTop = await page.evaluate(
    () => document.querySelector(".scroller")?.scrollTop ?? null,
  );
  const box = await target.boundingBox({ timeout: 10_000 });
  if (!box) throw new Error(`${JSON.stringify(step)} is not on screen`);
  return { x: Math.round(box.x + box.width / 2), y: Math.round(box.y + box.height / 2) };
}

async function runStep(page, step) {
  if (step.run !== undefined) return settle(page, step.run);
  if (step.wait !== undefined) return realWait(step.wait);
  if (step.waitFor !== undefined) {
    await locate(page, step).waitFor({ timeout: 20_000 });
    return settle(page);
  }
  if (step.type !== undefined) {
    await page.keyboard.type(step.type);
    return settle(page);
  }
  if (step.press !== undefined) {
    await page.keyboard.press(step.press);
    return settle(page);
  }
  if (step.click !== undefined || step.hover !== undefined) {
    const at = await center(page, step);
    step.at = at;
    if (step.click !== undefined) await page.mouse.click(at.x, at.y);
    else await page.mouse.move(at.x, at.y);
    return settle(page);
  }
  if (step.scrollIntoView !== undefined) {
    await locate(page, step).evaluate((el) => el.scrollIntoView({ block: "start" }));
    return settle(page);
  }
  if (step.scroll !== undefined) {
    await page.locator(step.scroll).evaluate((el, top) => {
      el.scrollTop = top === "bottom" ? el.scrollHeight : top;
      el.dispatchEvent(new Event("scroll"));
    }, step.top);
    return settle(page);
  }
  if (step.paste !== undefined) {
    await page.locator("textarea").evaluate((el, image) => {
      const bytes = Uint8Array.from(atob(image.data), (c) => c.charCodeAt(0));
      const data = new DataTransfer();
      data.items.add(new File([bytes], "pasted", { type: image.mimeType }));
      el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true }));
    }, step.paste);
    await realWait(200);
    return settle(page);
  }
  throw new Error(`Unknown step ${JSON.stringify(step)}`);
}

function stateInput(state) {
  return {
    page: state.page,
    query: state.query ?? "",
    epoch: EPOCH,
    chat: state.fixture ? readFixture(state.fixture) : null,
    pr: state.pr ? readFixture(state.pr) : null,
  };
}

async function captureWeb(chosenStates, out) {
  const { chromium } = loadPlaywright();
  if (!flag("--no-build")) {
    execFileSync("pnpm", ["exec", "vite", "build"], { cwd: root, stdio: "inherit" });
    execFileSync("pnpm", ["exec", "vite", "build", "--config", "vite.pr.config.mts"], {
      cwd: root,
      stdio: "inherit",
    });
  }
  const dist = path.join(root, "dist");
  const { server, port } = await serve(dist);
  let browser;
  try {
    browser = await chromium.launch(LAUNCH);
  } catch {
    ensureBrowser();
    browser = await chromium.launch(LAUNCH);
  }
  const bridge = fs.readFileSync(path.join(here, "fixtures", "bridge.js"), "utf8");
  const manifest = {};
  try {
    for (const state of chosenStates) {
      const context = await browser.newContext({
        viewport: state.viewport ?? VIEWPORT,
        deviceScaleFactor: SCALE,
        locale: "en-US",
        timezoneId: "UTC",
        colorScheme: "light",
      });
      const page = await context.newPage();
      const errors = [];
      page.on("pageerror", (error) => errors.push(error.message));
      const input = stateInput(state);
      const golden = { epoch: EPOCH, chat: input.chat, pr: input.pr };
      await page.addInitScript(`globalThis.__GOLDEN__ = ${JSON.stringify(golden)};\n${bridge}`);
      await page.clock.install({ time: EPOCH });
      await page.clock.pauseAt(EPOCH);
      const query = input.query ? `?${input.query}` : "";
      await page.goto(`http://127.0.0.1:${port}/${state.page}/index.html${query}`);
      await page.waitForLoadState("load");
      await realWait(300);
      await settle(page);
      const steps = structuredClone(state.steps ?? []);
      for (const step of steps) await runStep(page, step);
      await page.evaluate(() => document.fonts.ready);
      await realWait(state.settleMs ?? 150);
      const file = path.join(out, `${state.name}.png`);
      await page.screenshot({ path: file, animations: "disabled", caret: "hide" });
      manifest[state.name] = {
        page: state.page,
        viewport: state.viewport ?? VIEWPORT,
        query: input.query,
        fixture: state.fixture ?? null,
        pr: state.pr ?? null,
        steps,
      };
      if (errors.length > 0) console.warn(`${state.name}: page errors: ${errors.join(" | ")}`);
      console.log(`captured ${state.name}`);
      await context.close();
    }
  } finally {
    await browser.close();
    server.close();
  }
  return manifest;
}

function captureCommand(chosenStates, out, command) {
  const manifestFile = path.join(here, "manifest.json");
  const known = fs.existsSync(manifestFile)
    ? JSON.parse(fs.readFileSync(manifestFile, "utf8"))
    : {};
  const folder = fs.mkdtempSync(path.join(os.tmpdir(), "golden-states-"));
  for (const state of chosenStates) {
    const input = {
      state: state.name,
      viewport: { ...(state.viewport ?? VIEWPORT), scale: SCALE },
      ...stateInput(state),
      steps: known[state.name]?.steps ?? state.steps ?? [],
    };
    const file = path.join(folder, `${state.name}.json`);
    fs.writeFileSync(file, JSON.stringify(input, null, 2));
    const result = spawnSync(command, {
      shell: true,
      stdio: "inherit",
      env: { ...process.env, GOLDEN_STATE: file, GOLDEN_OUT: path.join(out, `${state.name}.png`) },
    });
    if (result.status !== 0) console.error(`${state.name}: ${command} exited ${result.status}`);
    else console.log(`rendered ${state.name}`);
  }
}

async function compare(dir) {
  const { chromium } = loadPlaywright();
  const browser = await chromium.launch({ headless: true });
  const page = await browser.newPage();
  let failed = 0;
  for (const state of chosen) {
    const expected = path.join(here, `${state.name}.png`);
    const actual = path.join(dir, `${state.name}.png`);
    if (!fs.existsSync(actual)) {
      console.log(`${state.name}: missing`);
      failed += 1;
      continue;
    }
    const url = (file) => `data:image/png;base64,${fs.readFileSync(file).toString("base64")}`;
    const result = await page.evaluate(
      async ([a, b]) => {
        const load = (src) =>
          new Promise((resolve) => {
            const img = new Image();
            img.onload = () => resolve(img);
            img.src = src;
          });
        const [left, right] = await Promise.all([load(a), load(b)]);
        if (left.width !== right.width || left.height !== right.height) {
          return { size: `${right.width}x${right.height} instead of ${left.width}x${left.height}` };
        }
        const pixels = (img) => {
          const canvas = new OffscreenCanvas(img.width, img.height);
          const ctx = canvas.getContext("2d");
          ctx.drawImage(img, 0, 0);
          return ctx.getImageData(0, 0, img.width, img.height);
        };
        const p = pixels(left);
        const q = pixels(right);
        const diff = new ImageData(p.width, p.height);
        let changed = 0;
        for (let i = 0; i < p.data.length; i += 4) {
          const delta = Math.max(
            Math.abs(p.data[i] - q.data[i]),
            Math.abs(p.data[i + 1] - q.data[i + 1]),
            Math.abs(p.data[i + 2] - q.data[i + 2]),
          );
          const off = delta > 0;
          if (off) changed += 1;
          diff.data[i] = off ? 255 : p.data[i] * 0.25 + 191;
          diff.data[i + 1] = off ? 0 : p.data[i + 1] * 0.25 + 191;
          diff.data[i + 2] = off ? 64 : p.data[i + 2] * 0.25 + 191;
          diff.data[i + 3] = 255;
        }
        const canvas = new OffscreenCanvas(p.width, p.height);
        canvas.getContext("2d").putImageData(diff, 0, 0);
        const blob = await canvas.convertToBlob({ type: "image/png" });
        const bytes = new Uint8Array(await blob.arrayBuffer());
        let binary = "";
        for (const b of bytes) binary += String.fromCharCode(b);
        return { changed, total: p.width * p.height, png: btoa(binary) };
      },
      [url(expected), url(actual)],
    );
    if (result.size) {
      console.log(`${state.name}: size ${result.size}`);
      failed += 1;
      continue;
    }
    fs.writeFileSync(path.join(dir, `${state.name}.diff.png`), Buffer.from(result.png, "base64"));
    const share = ((100 * result.changed) / result.total).toFixed(3);
    console.log(`${state.name}: ${result.changed} pixels differ (${share}%)`);
    if (result.changed > 0) failed += 1;
  }
  await browser.close();
  process.exit(failed > 0 ? 1 : 0);
}

const compareDir = option("--compare");
if (compareDir) {
  await compare(path.resolve(compareDir));
} else {
  const out = path.resolve(option("--out") ?? here);
  fs.mkdirSync(out, { recursive: true });
  const target = option("--target");
  if (target) captureCommand(chosen, out, target);
  else {
    const manifest = await captureWeb(chosen, out);
    if (out === here) {
      const file = path.join(here, "manifest.json");
      const previous = fs.existsSync(file) ? JSON.parse(fs.readFileSync(file, "utf8")) : {};
      fs.writeFileSync(file, `${JSON.stringify({ ...previous, ...manifest }, null, 2)}\n`);
    }
  }
}
