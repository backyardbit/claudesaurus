import fs from "node:fs";
import path from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { appPid, debugPort, evaluate, repairElectron, rex } from "./lib/app.mjs";

function history() {
  const session = fs.readFileSync("test/fixtures/hello.jsonl", "utf8").split("\n")[0];
  const messages = [session];
  for (let i = 0; i < 100; i++) {
    for (const [sessionUpdate, text] of [
      ["user_message_chunk", `Question ${i}`],
      [
        "agent_message_chunk",
        `${"A paragraph with **bold**, links and `inline code`. ".repeat(8)}\n\n`.repeat(2),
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
  if (mode !== "idle")
    window.claudesaurus.send({ type: "prompt", text: `bench-${mode}`, images: [] });
  const start = performance.now();
  let last = start;
  while (last - start < 5200) {
    await new Promise(requestAnimationFrame);
    const now = performance.now();
    if (now - last > 25) stalls.push({ at: Math.round(last - start), ms: Math.round(now - last) });
    gaps.push(now - last);
    last = now;
    view.scrollTop = 5000 + Math.round((now - start) * 1.5);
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
  await delay(4000);
  const port = debugPort(appPid(block));
  rex("send", "-s", block, "-b", block, "\x1b[48;40;100;1440;1800t");
  await evaluate(port, "document.fonts.ready.then(()=>true)");
  await delay(800);
  const size = await evaluate(port, "[innerWidth,innerHeight,devicePixelRatio]");
  console.log(size);
  if (Math.abs(size[0] * size[2] - 1800) > 2 || Math.abs(size[1] * size[2] - 1440) > 2)
    throw new Error("Expected an 1800 × 1440 pane");
  for (const mode of ["idle", "code", "prose"]) {
    console.log(await evaluate(port, `(${measure})(${JSON.stringify(mode)})`));
  }
} finally {
  fs.unlinkSync(file);
  rex("session", "kill", session.session_id);
}
