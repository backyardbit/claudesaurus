import fs from "node:fs";
import path from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { appPid, debugPort, evaluate, repairElectron, rex } from "./lib/app.mjs";

const historyOnly = process.argv.includes("--history");

const highlighted = process.argv.includes("--highlighted");

function history() {
  const turns = highlighted ? 10 : historyOnly ? 500 : 100;
  const session = fs.readFileSync("test/fixtures/hello.jsonl", "utf8").split("\n")[0];
  const messages = [session];
  for (let i = 0; i < turns; i++) {
    for (const [sessionUpdate, text] of [
      ["user_message_chunk", `Question ${i}`],
      [
        "agent_message_chunk",
        highlighted
          ? "```typescript\n" +
            `const render${i} = (value: number) => Math.sqrt(value * 2);\n`.repeat(600) +
            "```"
          : `${"A paragraph with **bold**, links and `inline code`. ".repeat(8)}\n\n`.repeat(2),
      ],
    ]) {
      messages.push(
        JSON.stringify({
          type: "update",
          update: { sessionUpdate, content: { type: "text", text }, messageId: i + sessionUpdate },
        }),
      );
    }
  }
  messages.push(JSON.stringify({ type: "historyLoaded" }));
  return messages.join("\n");
}

async function measure(mode) {
  const view = document.querySelector(".scroller");
  if (!view || view.scrollHeight < 14000) throw new Error("Expected a long replay");
  const gaps = [];
  const stalls = [];
  view.scrollTop = 5000;
  const speed = mode === "highlighted" ? 16 : 1.5;
  if (mode === "highlighted") await new Promise((resolve) => setTimeout(resolve, 400));
  if (mode === "code" || mode === "prose")
    window.claudesaurus.send({ type: "prompt", text: `bench-${mode}`, images: [] });
  const start = performance.now();
  let last = start;
  while (last - start < 5200) {
    await new Promise(requestAnimationFrame);
    const now = performance.now();
    if (now - last > 25) stalls.push({ at: Math.round(last - start), ms: Math.round(now - last) });
    gaps.push(now - last);
    last = now;
    view.scrollTop = 5000 + Math.round((now - start) * speed);
  }
  if (mode === "highlighted") {
    if (view.scrollTop < 87000) throw new Error("Did not traverse highlighted blocks");
    await new Promise((resolve) => setTimeout(resolve, 400));
    const ranges = Array.from(CSS.highlights.get("syntax-keyword") ?? []);
    const viewport = view.getBoundingClientRect();
    if (
      !ranges.some((range) => {
        const rect = range.startContainer.parentElement.getBoundingClientRect();
        return rect.top < viewport.bottom && rect.bottom > viewport.top;
      })
    )
      throw new Error("Expected syntax highlighting in view");
  }
  if (view.scrollTop < 12700) throw new Error("Scroll did not reach target");
  const answer = Array.from(document.querySelectorAll(".markdown")).at(-1);
  if (mode === "code" && answer?.querySelector("pre")?.textContent.split("\n").length !== 601)
    throw new Error("Code stream did not complete");
  if (mode === "prose" && answer?.querySelectorAll("p").length !== 150)
    throw new Error("Prose stream did not complete");
  gaps.sort((a, b) => a - b);
  const percentile = (p) => Number(gaps[Math.floor(p * (gaps.length - 1))].toFixed(1));
  return {
    mode,
    frames: gaps.length,
    p95: percentile(0.95),
    p99: percentile(0.99),
    max: percentile(1),
    over25: stalls.length,
    stalls,
  };
}

async function measureHistory() {
  const view = document.querySelector(".scroller");
  const frame = () => new Promise(requestAnimationFrame);
  view.scrollTop = view.scrollHeight;
  await frame();
  await frame();
  const times = [];
  for (let i = 0; i < 10; i++) {
    await frame();
    const start = performance.now();
    document.querySelector(".map-rail button").click();
    await Promise.resolve();
    const list = document.querySelector(".map-results");
    if (!list?.offsetHeight) throw new Error("History did not open");
    times.push(performance.now() - start);
    await frame();
    await frame();
    const selected = list.querySelector("[data-choice]");
    const bounds = list.getBoundingClientRect();
    if (
      selected?.lastElementChild.textContent !== "Question 499" ||
      selected.getBoundingClientRect().top < bounds.top - 1 ||
      selected.getBoundingClientRect().bottom > bounds.bottom + 1
    )
      throw new Error("Last message is not in view");
    if (i < 9) document.querySelector(".map-history button").click();
  }
  const list = document.querySelector(".map-results");
  list.scrollTop = 0;
  await frame();
  await frame();
  window.claudesaurus.send({ type: "prompt", text: "wait", images: [] });
  const deadline = performance.now() + 2000;
  while (document.querySelector(".map-history header span")?.textContent !== "501") {
    if (performance.now() > deadline) throw new Error("New prompt did not reach history");
    await frame();
  }
  await frame();
  if (list.scrollTop !== 0) throw new Error("New prompt moved the history list");
  const search = document.querySelector(".map-history input");
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(
    search,
    "Question 42",
  );
  search.dispatchEvent(new Event("input", { bubbles: true }));
  await frame();
  const press = (key) => search.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true }));
  press("ArrowDown");
  await frame();
  if (
    document.querySelector(".map-results [data-choice] span:last-child")?.textContent !==
    "Question 420"
  )
    throw new Error("Keyboard selection failed");
  press("Enter");
  await frame();
  await frame();
  if (
    document.querySelector(".map-history") ||
    !document.querySelector(".map-marks [aria-current]")?.ariaLabel.includes("Question 420")
  )
    throw new Error("Jump to filtered prompt failed");
  return { openAndLayoutMs: times.map((n) => Number(n.toFixed(1))) };
}

repairElectron();
fs.mkdirSync(".tmp", { recursive: true });
const file = path.resolve(`.tmp/scroll-${process.pid}.jsonl`);
fs.writeFileSync(file, history());
const session = JSON.parse(
  rex(
    "new",
    "--json",
    "--cwd",
    process.cwd(),
    "--",
    "env",
    `CLAUDESAURUS_REPLAY=${file}`,
    process.execPath,
    "bin/claudesaurus.mjs",
  ),
);
const block = session.initial_windows[0].block_ids[0];
process.env.REX_BLOCK = block;
try {
  await delay(historyOnly ? 6500 : 4000);
  const port = debugPort(appPid(block));
  rex("send", "-s", block, "-b", block, "\x1b[48;40;100;1440;1800t");
  await evaluate(port, "document.fonts.ready.then(()=>true)");
  await delay(800);
  const size = await evaluate(port, "[innerWidth,innerHeight,devicePixelRatio]");
  console.log(size);
  if (Math.abs(size[0] * size[2] - 1800) > 2 || Math.abs(size[1] * size[2] - 1440) > 2)
    throw new Error("Expected an 1800 × 1440 pane");
  if (historyOnly) {
    console.log(await evaluate(port, `(${measureHistory})()`));
  } else {
    for (const mode of highlighted ? ["highlighted"] : ["idle", "code", "prose"]) {
      console.log(await evaluate(port, `(${measure})(${JSON.stringify(mode)})`));
    }
  }
} finally {
  fs.unlinkSync(file);
  rex("session", "kill", session.session_id);
}
