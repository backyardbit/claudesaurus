import fs from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";

const dir = path.resolve("spec/golden");
const out = path.resolve(".tmp/widget-oracle");
fs.mkdirSync(out, { recursive: true });
const source = fs.readFileSync(path.join(dir, "capture.mjs"), "utf8");
const oracle = fs.readFileSync("go/internal/ui/spike/oracle/dump.mjs", "utf8");
const dump = oracle
  .slice(oracle.indexOf("const dump ="), oracle.indexOf("fs.writeFileSync(outFile"))
  .replace(
    "root: walk(document.body)",
    "workingTick: window.__workingTick, timers: window.__timers, random: window.__random, messages: window.__messages, now: Date.now(), root: walk(document.body)",
  )
  .replace(
    "box: rect(node.getBoundingClientRect()),",
    "id: node.getAttribute('data-tool'), hover: node.matches(':hover'), box: rect(node.getBoundingClientRect()),",
  );
const script = source
  .replace("path.dirname(fileURLToPath(import.meta.url))", JSON.stringify(dir))
  .replace(
    "await page.clock.pauseAt(EPOCH);",
    `
 await page.clock.pauseAt(EPOCH);
 await page.addInitScript(() => {
  window.__timers = [];
  window.__random = [];
  const random = Math.random;
  Math.random = () => {
    const v=random();
    window.__random.push(v);
    return v;
  };
  const timer=window.setInterval;
  window.setInterval=(fn,delay,...args)=>{
    if(Math.abs(delay - 1000/12)<.001) return timer((...params)=>{
      window.__workingTick=Date.now();
      fn(...params);
    },delay,...args);
    if(Math.abs(delay - 1000/30)>.001) return timer(fn,delay,...args);
    const start=performance.now();
    return timer((...params)=>{
      window.__timers.push([performance.now()-start,window.__random.length]);
      fn(...params);
    },delay,...args);
  };
 });`,
  )
  .replace(
    "await page.screenshot({ path: file",
    `
 if(state.name.startsWith("celebration-")){
   await page.addStyleTag({content:"body * {visibility:hidden!important} .celebration,.celebration * {visibility:visible!important} body {background:var(--bg)!important}"});
 }else{
   await page.addStyleTag({content:".chip.jump {visibility:hidden!important}"});
 }
 await page.screenshot({ path: file`,
  )
  .replace(
    "const errors = [];",
    `
 await page.addInitScript(() => window.__messages = []);
 await page.route("**/assets/index-*.js", async route => {
 const response = await route.fetch();
 const body = (await response.text()).replace(/\\.subscribe\\((\\w+)=>\\{if\\(\\1\\.type===.toast./, (s,id)=>s.replace("{if(", "{window.__messages.push([Date.now(),"+id+"]);if("));
 await route.fulfill({response,body});
 });
 const errors = [];`,
  )
  .replace(
    "manifest[state.name] = {",
    dump +
      'fs.writeFileSync(file.replace(".png",".json"), JSON.stringify(dump)); manifest[state.name] = {',
  );
const names = JSON.parse(fs.readFileSync(path.join(dir, "states.json")))
  .states.map((s) => s.name)
  .filter((n) =>
    /^(tool|question|permission|celebration|plan|conversation-unfolded|notices)/.test(n),
  );
const subset = process.argv.slice(2);
process.argv.splice(
  2,
  subset.length,
  "--out",
  out,
  "--no-build",
  "--only",
  (subset.length ? subset : names).join(","),
);
const file = path.join(out, "capture.mjs");
fs.writeFileSync(file, script);
await import(pathToFileURL(file));
