// Run after spec/golden/capture.mjs has installed pinned Playwright.
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { chromium } from "../../../.tmp/golden-tools/node_modules/playwright-core/index.mjs";

const out = ".tmp/composer";
fs.mkdirSync(out, { recursive: true });
const server = http.createServer((req, res) => {
  const file = path.resolve("dist", `.${new URL(req.url, "http://localhost").pathname}`);
  if (
    !file.startsWith(`${path.resolve("dist")}/`) ||
    !fs.statSync(file, { throwIfNoEntry: false })?.isFile()
  )
    return res.writeHead(404).end();
  res.setHeader(
    "Content-Type",
    {
      ".html": "text/html",
      ".js": "text/javascript",
      ".css": "text/css",
      ".svg": "image/svg+xml",
      ".woff2": "font/woff2",
    }[path.extname(file)] ?? "application/octet-stream",
  );
  fs.createReadStream(file).pipe(res);
});
await new Promise((r) => server.listen(0, "127.0.0.1", r));
const browser = await chromium.launch({
  channel: "chromium",
  headless: true,
  args: ["--force-device-scale-factor=2"],
});
const epoch = Date.parse("2026-12-01T12:00:00Z");
const read = (name) => fs.readFileSync(`spec/golden/${name}`, "utf8");
function fixture(name) {
  const f = JSON.parse(read(`fixtures/${name}.json`));
  f.messages = f.messages.flatMap((s) =>
    Array.isArray(s) ? [s] : fixture(s.$include.slice(0, -5)).messages,
  );
  return f;
}
try {
  console.log(browser.version());
  for (const state of JSON.parse(read("states.json")).states) {
    const { name } = state;
    if (
      !/^(welcome-light|slash-menu|model-menu|resume-menu|agent-menu|chip-|other-agent|queue|suggestion|attachment)/.test(
        name,
      )
    )
      continue;
    const page = await browser.newPage({
      viewport: { width: 800, height: 600 },
      deviceScaleFactor: 2,
      timezoneId: "UTC",
      locale: "en-US",
      colorScheme: "light",
    });
    const chat = fixture(state.fixture ?? "session");
    if (!state.fixture) {
      chat.messages.pop();
      chat.messages[1][1].session.configOptions[1].currentValue = "medium";
      chat.replies = {
        listSessions: [
          [
            0,
            {
              type: "sessions",
              sessions: ["Fix the flaky upload test", "Add dark mode", null].map((title, i) => ({
                sessionId: `mock-${i}`,
                title,
                updatedAt: new Date(epoch - [2, 30, 216][i] * 3600000).toISOString(),
              })),
            },
          ],
        ],
      };
    }
    await page.addInitScript(
      `globalThis.__GOLDEN__=${JSON.stringify({ epoch, chat })};globalThis.messages=[];${read("fixtures/bridge.js").replace("for (const listener", "messages.push(message);for (const listener")}`,
    );
    await page.clock.install({ time: epoch });
    await page.clock.pauseAt(epoch);
    await page.goto(`http://127.0.0.1:${server.address().port}/ui/index.html`);
    const advance = async (ms) => {
      await page.clock.runFor(ms);
      await new Promise((r) => setTimeout(r, 75));
    };
    await advance(400);
    for (const step of state.steps) {
      if (step.type) await page.keyboard.type(step.type);
      if (step.press) await page.keyboard.press(step.press);
      if (step.click) await page.locator(step.click).click({ force: true });
      if (step.paste)
        await page.locator("textarea").evaluate((el, i) => {
          const d = new DataTransfer();
          d.items.add(
            new File([Uint8Array.from(atob(i.data), (x) => x.charCodeAt(0))], "paste", {
              type: i.mimeType,
            }),
          );
          el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: d, bubbles: true }));
        }, step.paste);
      await advance(400 + (step.run ?? 0));
    }
    await page.evaluate(() => document.fonts.ready);
    await advance(500);
    const data = await page.evaluate(() => {
      const rect = ({ x, y, width, height }) => [x, y, width, height];
      function walk(n) {
        if (n.nodeType === 3) {
          if (!n.textContent.trim()) return null;
          const r = document.createRange();
          r.selectNodeContents(n);
          return { text: n.textContent, lines: [...r.getClientRects()].map(rect) };
        }
        if (n.nodeType !== 1) return null;
        return {
          tag: n.localName,
          cls: (n.getAttribute("class") ?? "").trim(),
          box: rect(n.getBoundingClientRect()),
          children: n.localName === "svg" ? [] : [...n.childNodes].map(walk).filter(Boolean),
        };
      }
      return { messages, root: walk(document.querySelector(".composer-wrap")) };
    });
    fs.writeFileSync(`${out}/${name}.json`, JSON.stringify({ ...data, steps: state.steps }));
    await page.screenshot({ path: `${out}/${name}.png`, caret: "hide", animations: "disabled" });
    console.log(name, data.root.box);
    if (name === "welcome-light") {
      const trace = [];
      const session = await page.context().newCDPSession(page);
      for (const action of [
        { type: "one two" },
        { cmd: "moveWordLeft" },
        { cmd: "moveRightAndModifySelection" },
        { type: "T" },
        { cmd: "moveToRightEndOfLine" },
        { key: "Shift+Enter" },
        { type: "line" },
        { cmd: "deleteWordBackward" },
        { cmd: "undo" },
        { cmd: "redo" },
        { ime: "に" },
        { ime: "日本" },
        { insert: "日本" },
        { insert: "\nhello".repeat(2500) },
      ]) {
        if (action.type) await page.keyboard.type(action.type);
        if (action.key) await page.keyboard.press(action.key);
        if (action.cmd)
          await session.send("Input.dispatchKeyEvent", {
            type: "rawKeyDown",
            commands: [action.cmd],
          });
        if (action.ime)
          await session.send("Input.imeSetComposition", {
            text: action.ime,
            selectionStart: action.ime.length,
            selectionEnd: action.ime.length,
          });
        if (action.insert) await page.keyboard.insertText(action.insert);
        await advance(100);
        trace.push({
          action,
          ...(await page.locator("textarea").evaluate((n) => ({
            value: n.value,
            start: n.selectionStart,
            end: n.selectionEnd,
            height: n.clientHeight,
            scroll: n.scrollHeight,
          }))),
        });
      }
      fs.writeFileSync(`${out}/editor.json`, JSON.stringify(trace));
    }
    await page.close();
  }
} finally {
  await browser.close();
  server.close();
}
