import fs from "node:fs";
import path from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { appPid, debugPort, evaluate, repairElectron, rex } from "./lib/app.mjs";

const modelsOnly = process.argv.includes("--models");
const historyOnly = process.argv.includes("--history");

const highlighted = process.argv.includes("--highlighted");

function history() {
  const turns = highlighted ? 10 : historyOnly ? 500 : 100;
  const session = fs.readFileSync("test/fixtures/hello.jsonl", "utf8").split("\n")[0];
  const fixture = JSON.parse(session);
  if (modelsOnly) {
    const model = fixture.session.configOptions.find((option) => option.id === "model");
    model.options = Array.from({ length: 140 }, (_, i) => ({
      name: `Model ${i}`,
      value: `model${i}`,
    }));
    model.currentValue = "model0";
  }
  const messages = [JSON.stringify(fixture)];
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

async function measureUsageUploads(limits) {
  const wait = (ms) => new Promise((r) => setTimeout(r, ms));
  const button = document.querySelector(".spend-button");
  button.click();
  await new Promise(requestAnimationFrame);
  const metrics = [...document.querySelectorAll('fieldset[aria-label="Usage metric"] button')];
  const previous = metrics.find((b) => b.getAttribute("aria-pressed") === "true");
  const passes = [];
  if (limits) metrics.find((b) => b.textContent === "Limits").click();
  try {
    const deadline = performance.now() + 5000;
    while (
      !document.querySelector(
        limits
          ? ".usage-limits-stack:not([aria-busy=true])"
          : '.usage-scroll :is(.usage-stack[aria-busy="false"], .usage-limits-stack:not([aria-busy="true"]))',
      )
    ) {
      if (performance.now() >= deadline) throw new Error("Usage report did not finish loading");
      await new Promise(requestAnimationFrame);
    }
    await wait(350);
    const view = document.querySelector(".usage-scroll");
    if (!view || !document.querySelector("dialog.spending[open]")) throw Error("usage not open");
    const range = view.scrollHeight - view.clientHeight;
    if (range < 90) throw Error("Choose a usage report with at least 90px of overflow");
    if (view.getBoundingClientRect().left > 1) {
      for (const x of [2, innerWidth - 2]) {
        const target = document.elementFromPoint(x, view.getBoundingClientRect().top + 30);
        const before = view.scrollTop;
        target.dispatchEvent(new WheelEvent("wheel", { bubbles: true, deltaY: 24 }));
        if (Math.abs(view.scrollTop - before - 24) > 1) throw Error("Usage gutter wheel missed");
      }
      view.scrollTop = 0;
    }
    if (limits) {
      const bar = view.querySelector(".usage-limit-bar");
      if (!bar) throw Error("Limits benchmark needs a limit bar");
      const enter = () => bar.dispatchEvent(new MouseEvent("mouseover", { bubbles: true }));
      const leave = () =>
        bar.dispatchEvent(
          new MouseEvent("mouseout", { bubbles: true, relatedTarget: document.body }),
        );
      enter();
      await new Promise(requestAnimationFrame);
      const flashed = view.querySelector(".usage-limit-popover");
      leave();
      await wait(250);
      if (flashed || view.querySelector(".usage-limit-popover"))
        throw Error("Passing over a bar opened limit details");
      enter();
      await wait(250);
      if (!view.querySelector(".usage-limit-popover"))
        throw Error("Missing limit details on hover");
      leave();
      await wait(100);
    }
    const plot = view.querySelector(".usage-plot");
    if (plot) {
      const rect = plot.getBoundingClientRect();
      for (const frac of [0.05, 0.5, 0.95]) {
        plot.dispatchEvent(
          new MouseEvent("mousemove", {
            bubbles: true,
            clientX: rect.left + frac * rect.width,
            clientY: rect.top + rect.height / 2,
          }),
        );
        await wait(50);
        if (!plot.querySelector(".usage-tooltip")) throw Error("missing tooltip");
      }
      plot.dispatchEvent(
        new MouseEvent("mouseout", { bubbles: true, relatedTarget: document.body }),
      );
      await wait(100);
      if (plot.querySelector(".usage-tooltip")) throw Error("tooltip stuck");
    }
    for (const label of ["down", "up"]) {
      await wait(350);
      const delta = Math.min(12, Math.floor(range / 90));
      const start = Date.now();
      for (let i = 1; i <= 90; i++) {
        await new Promise(requestAnimationFrame);
        view.scrollTop = (label === "down" ? i : 90 - i) * delta;
      }
      await wait(150);
      if (Math.abs(view.scrollTop - (label === "down" ? 90 * delta : 0)) > 1)
        throw Error("scroll missed");
      passes.push({
        step: `${label} ${delta}px ${view.clientWidth}w chart=${!!plot}`,
        start,
        end: Date.now(),
      });
    }
  } finally {
    if (limits) previous.click();
    document.querySelector('[aria-label="Close usage"]').click();
  }
  await wait(100);
  if (document.querySelector("dialog.spending[open]")) throw Error("usage failed to close");
  return passes;
}

async function measureModels() {
  const frame = () => new Promise(requestAnimationFrame);
  document.querySelector('[title^="Choose a model"]').click();
  await frame();
  document.querySelector('.model-rail [title="All models"]').click();
  await frame();
  const input = document.querySelector(".model-search input");
  const list = document.querySelector(".model-results");
  const first = list.firstElementChild;
  const select = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set;
  const timings = { arrows: [], typing: [] };
  for (let i = 0; i < 60; i++) {
    await frame();
    const start = performance.now();
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
    await Promise.resolve();
    const active = list.querySelector("[data-active]");
    const bounds = active.getBoundingClientRect();
    timings.arrows.push(performance.now() - start);
    if (active !== list.children[i] || bounds.bottom > list.getBoundingClientRect().bottom + 1)
      throw new Error("Model selection missed its row");
  }
  for (const query of ["m", "mo", "mod", "mode", "model", "", "model139"]) {
    await frame();
    const start = performance.now();
    select.call(input, query);
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await Promise.resolve();
    const top = list.scrollTop;
    timings.typing.push(performance.now() - start);
    if (!list.isConnected || top > 1) throw new Error("Model list remounted or did not reset");
    if (
      query !== "model139" &&
      (list.firstElementChild !== first || list.childElementCount !== 140)
    )
      throw new Error("Matching rows were replaced");
  }
  if (list.childElementCount !== 1 || !list.textContent.includes("Model 139"))
    throw new Error("Model filtering failed");
  return Object.fromEntries(
    Object.entries(timings).map(([name, values]) => {
      values.sort((a, b) => a - b);
      return [
        name,
        {
          medianMs: Number(values[Math.floor(values.length / 2)].toFixed(1)),
          maxMs: Number(values.at(-1).toFixed(1)),
        },
      ];
    }),
  );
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

async function measureListUploads() {
  document.querySelector(".map-rail button").click();
  await new Promise(requestAnimationFrame);
  const list = document.querySelector(".map-results");
  const panel = list.closest(".map-history");
  const transcript = document.querySelector(".scroller");
  const before = transcript.scrollTop;
  list.scrollTop = 1000;
  await new Promise((resolve) => setTimeout(resolve, 450));
  const start = Date.now();
  for (let i = 1; i <= 120; i++) {
    await new Promise(requestAnimationFrame);
    list.scrollTop = 1000 + i * 12;
  }
  await new Promise((resolve) => setTimeout(resolve, 150));
  const box = panel.getBoundingClientRect();
  const bounds = panel.offsetParent.getBoundingClientRect();
  if (
    Math.abs(box.top + box.bottom - bounds.top - bounds.bottom) > 2 ||
    Math.abs(list.scrollTop - 2440) > 1 ||
    transcript.scrollTop !== before
  )
    throw new Error("History list lost its position or moved the transcript");
  return [{ step: 12, start, end: Date.now() }];
}

async function measureUploads(gutters) {
  const view = document.querySelector(".scroller");
  const viewport = view.parentElement;
  const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
  view.scrollTop = 5000;
  await wait(450);
  const jump = document.querySelector(".chip.jump");
  const inset = view.getBoundingClientRect().left - viewport.getBoundingClientRect().left;
  const insetLayout = inset > 1;
  if (!jump || gutters !== insetLayout) throw new Error("Unexpected scroll layout");
  if (gutters) {
    const rail = document.querySelector(".map-rail").getBoundingClientRect();
    if (rail.right > view.getBoundingClientRect().left + 0.1)
      throw new Error("Rail overlaps the scroll surface");
    const rect = jump.getBoundingClientRect();
    if (
      rect.left < view.getBoundingClientRect().right ||
      !jump.contains(
        document.elementFromPoint(rect.left + rect.width / 2, rect.top + rect.height / 2),
      )
    )
      throw new Error("Latest overlaps the scroll surface or is unreachable");
    const bounds = viewport.getBoundingClientRect();
    for (const x of [bounds.left + 2, bounds.right - 2]) {
      const target = document.elementFromPoint(x, bounds.top + 50);
      if (target !== viewport && !target.closest(".map-rail"))
        throw new Error("Gutter does not receive wheel input");
      for (const deltaY of [3, 115, -115, -3]) {
        const before = view.scrollTop;
        target.dispatchEvent(new WheelEvent("wheel", { bubbles: true, deltaY }));
        if (Math.abs(view.scrollTop - before - deltaY) > 1)
          throw new Error("Lost or doubled gutter wheel");
      }
    }
    for (const target of [viewport, document.querySelector(".map-rail")]) {
      const before = view.scrollTop;
      target.dispatchEvent(new WheelEvent("wheel", { bubbles: true, deltaY: 24 }));
      if (Math.abs(view.scrollTop - before - 24) > 1) throw new Error("Lost or doubled wheel");
    }
  }
  const passes = [];
  for (const step of [3, 14, 115]) {
    view.scrollTop = 5000;
    await wait(300);
    for (const direction of [1, -1]) {
      const start = Date.now();
      for (let i = 1; i <= 90; i++) {
        await new Promise(requestAnimationFrame);
        view.scrollTop = 5000 + (direction === 1 ? i : 90 - i) * step;
      }
      await wait(150);
      if (Math.abs(view.scrollTop - (5000 + (direction === 1 ? 90 : 0) * step)) > 1)
        throw new Error("Scroll missed target");
      passes.push({ step: direction * step, start, end: Date.now() });
    }
  }
  jump.click();
  await wait(150);
  if (
    document.querySelector(".chip.jump") ||
    view.scrollHeight - view.clientHeight - view.scrollTop > 24
  )
    throw new Error("Latest did not resume following");
  return passes;
}

function reportUploads(trace, passes) {
  const frames = fs.readFileSync(trace, "utf8").trim().split("\n").map(JSON.parse);
  for (const { step, start, end } of passes) {
    const batch = frames.filter(({ time }) => time >= start && time < end);
    const uploads = batch.reduce((sum, f) => sum + f.uploads, 0);
    const pixels = batch.reduce((sum, f) => sum + f.pixels, 0);
    if (!uploads) throw new Error("Missing Kitty upload data");
    console.log({
      step,
      frames: batch.length,
      uploads,
      megapixels: Number((pixels / 1e6).toFixed(2)),
    });
  }
}

const gutters = !process.argv.includes("--no-scroll-gutters");
const limits = process.argv.includes("--limits");
const usage = limits || process.argv.includes("--usage");
const trace =
  usage || process.argv.includes("--uploads")
    ? path.resolve(`.tmp/uploads-${process.pid}.jsonl`)
    : null;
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
    ...(gutters ? ["-u", "CLAUDESAURUS_SCROLL_GUTTERS"] : ["CLAUDESAURUS_SCROLL_GUTTERS=0"]),
    `CLAUDESAURUS_REPLAY=${file}`,
    ...(trace ? [`SCROLL_TRACE=${trace}`] : []),
    process.execPath,
    ...(trace ? ["--import", path.resolve("scripts/lib/scroll-uploads.mjs")] : []),
    "bin/claudesaurus.mjs",
  ),
);
const block = session.initial_windows[0].block_ids[0];
process.env.REX_BLOCK = block;
if (trace) fs.writeFileSync(trace, "");
try {
  await delay(historyOnly ? 6500 : 4000);
  const port = debugPort(appPid(block));
  const width = process.argv.includes("--split")
    ? 1200
    : process.argv.includes("--wide")
      ? 3000
      : 1800;
  rex("send", "-s", session.session_id, "-b", block, `\x1b[48;40;100;1440;${width}t`);
  await evaluate(port, "document.fonts.ready.then(()=>true)");
  await delay(800);
  const size = await evaluate(port, "[innerWidth,innerHeight,devicePixelRatio]");
  console.log({ size, gutters });
  if (Math.abs(size[0] * size[2] - width) > 2 || Math.abs(size[1] * size[2] - 1440) > 2)
    throw new Error(`Expected a ${width} × 1440 pane`);
  if (usage) {
    reportUploads(trace, await evaluate(port, `(${measureUsageUploads})(${limits})`));
  } else if (modelsOnly) {
    console.log(await evaluate(port, `(${measureModels})()`));
  } else if (trace && historyOnly) {
    reportUploads(trace, await evaluate(port, `(${measureListUploads})()`));
  } else if (trace) {
    reportUploads(trace, await evaluate(port, `(${measureUploads})(${gutters})`));
  } else if (historyOnly) {
    console.log(await evaluate(port, `(${measureHistory})()`));
  } else {
    for (const mode of highlighted ? ["highlighted"] : ["idle", "code", "prose"]) {
      console.log(await evaluate(port, `(${measure})(${JSON.stringify(mode)})`));
    }
  }
} finally {
  rex("session", "kill", session.session_id);
  if (trace) fs.rmSync(trace, { force: true });
  fs.unlinkSync(file);
}
