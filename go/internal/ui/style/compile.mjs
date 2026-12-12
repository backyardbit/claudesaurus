import { readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";

const require = createRequire(import.meta.url);
const postcss = createRequire(require.resolve("vite"))("postcss");
const dir = fileURLToPath(new URL("../../../../src/ui/", import.meta.url));
const allowed = new Set(
  `--animate-ghost-pulse --background --code-background --code-foreground --color-accent --color-accent-foreground --color-background --color-border --color-card --color-destructive --color-destructive-foreground --color-error --color-foreground --color-info --color-info-foreground --color-input --color-muted --color-muted-foreground --color-placeholder --color-popover --color-popover-foreground --color-primary --color-primary-foreground --color-ring --color-secondary --color-success --color-warning --control-radius --destructive --diffs-font-family --diffs-header-font-family --error --error-foreground --font-mono --font-sans --foreground --info-foreground --muted-foreground --primary --radius --radius-2xl --radius-lg --radius-md --radius-sm --success --success-foreground --panel-width --span --at --accent --bg --blue --claude --column --eggshell --eye --faint --fg --green --hover --line --mine-fg --mine --mono --muted --red --sans --skin-dark --skin-light --status --thumb --well --yellow --effort-color --context-color --context-fraction --effort-fraction --stop --logo
-webkit-box-orient -webkit-font-smoothing -webkit-line-clamp align-items align-self appearance background-clip background border-bottom-color border-bottom-width border-bottom border-collapse border-color border-left border-radius border-right border-top border bottom box-shadow box-sizing color-scheme color column-gap container-type container content cursor display fill flex-basis flex-direction flex-shrink flex-wrap flex font-family font-size font-style font-variant-numeric font-weight font gap grid-column grid-template-columns height inset justify-content left letter-spacing line-height margin-bottom margin-left margin-right margin-top margin mask max-height max-width min-height min-width opacity outline-offset outline overflow-wrap overflow-x overflow-y overflow padding-bottom padding-left padding-right padding-top padding padding-block place-items pointer-events position resize right row-gap scrollbar-width stroke-dasharray stroke-linecap stroke-linejoin stroke-width stroke tab-size text-align text-decoration text-overflow top transform-origin transform transition-delay transition user-select visibility white-space width z-index animation animation-timing-function list-style word-break vertical-align text-underline-offset`.split(
    /\s+/,
  ),
);
function selectors(s) {
  let i = 0;
  function list() {
    const result = [];
    do {
      const tests = [];
      let score = 0;
      while (i < s.length && !",)".includes(s[i])) {
        const m = /^(\s*[>+~]\s*|\s+|\*|[.#]?[\w-]+|\[[\w-]+(?:="?[^"\]]+"?)?\]|::?[\w-]+)/.exec(
          s.slice(i),
        );
        if (!m) throw Error(s.slice(i));
        i += m[0].length;
        const op = m[0].trim() || " ";
        const t = { op };
        if ([":is", ":has", ":not"].includes(op)) {
          if (s[i++] !== "(") throw Error(s);
          t.any = list();
          if (s[i++] !== ")") throw Error(s);
          score += Math.max(...t.any.map((x) => x.score));
        } else if (![" ", ">", "+", "~", "*"].includes(op)) {
          if (
            op.startsWith(":") &&
            !/^:(root|hover|focus|focus-visible|focus-within|active|disabled|first-child|last-child|:placeholder|:selection|:before|:after|:-webkit-(scrollbar(-thumb)?|slider-(thumb|runnable-track)))$/.test(
              op,
            )
          )
            throw Error(op);
          score += op.startsWith("#") ? 10000 : /^[.[:]/.test(op) && !op.startsWith("::") ? 100 : 1;
        }
        tests.push(t);
      }
      if (!tests.length) throw Error(s);
      result.push({ score, tests: tests.reverse() });
      if (s[i] !== ",") break;
      i++;
      while (/\s/.test(s[i])) i++;
    } while (i < s.length);
    return result;
  }
  const result = list();
  if (i !== s.length) throw Error(s);
  return result;
}
const keywords = {
  display: "block inline inline-block flex inline-flex grid inline-grid none -webkit-box",
  position: "static relative absolute fixed",
  overflow: "visible hidden auto",
  "overflow-x": "visible hidden auto",
  "overflow-y": "visible hidden auto",
  "box-sizing": "border-box content-box",
  "text-align": "left center right",
  "align-items": "baseline center flex-start flex-end",
  "align-self": "center flex-start",
  "justify-content": "center flex-end space-between",
  "flex-wrap": "wrap",
  "flex-direction": "column",
  "white-space": "normal pre nowrap pre-wrap",
  "overflow-wrap": "anywhere normal",
  "pointer-events": "none auto",
  "font-style": "italic",
  "font-variant-numeric": "tabular-nums",
  "text-overflow": "ellipsis",
  "scrollbar-width": "none thin",
  "container-type": "size",
  "user-select": "none",
  resize: "none",
  appearance: "none",
  "stroke-linecap": "round butt",
  "stroke-linejoin": "round",
  "color-scheme": "dark light",
  "border-collapse": "collapse",
  "place-items": "center",
  "-webkit-line-clamp": "2 3",
  "-webkit-box-orient": "vertical",
  "-webkit-font-smoothing": "antialiased",
};
const rules = [];
function walk(node, parent = "", conditions = []) {
  let decl = [];
  function flush() {
    if (!decl.length) return;
    for (const selector of selectors(parent)) rules.push({ ...selector, conditions, decl });
    decl = [];
  }
  for (const n of node.nodes) {
    if (n.type === "comment") continue;
    if (n.type === "decl") {
      if (!allowed.has(n.prop) || n.important) throw n.error(n.prop);
      for (const m of n.value.matchAll(/([\w-]+)\(/g))
        if (
          !/^(var|color-mix|calc|min|max|minmax|rotate|translate[XY]?|skew|linear-gradient|steps|oklch|url)$/.test(
            m[1],
          )
        )
          throw n.error(m[1]);
      if (Object.hasOwn(keywords, n.prop) && !keywords[n.prop].split(" ").includes(n.value))
        throw n.error(n.value);
      for (const m of n.value.matchAll(/(?<![\w#-])(?:-?\d*\.)?\d+([a-zA-Z]+)\b/g))
        if (!/^(px|rem|em|vw|vh|cqh|deg|s|ms|fr)$/.test(m[1])) throw n.error(m[0]);
      if (
        n.prop === "grid-template-columns" &&
        !/^(0\.8rem minmax\(0, 1fr\) auto auto|1\.15rem minmax\(0, 1fr\) auto)$/.test(n.value)
      )
        throw n.error(n.value);
      if (n.prop === "grid-column" && n.value !== "2 / -1") throw n.error(n.value);
      if (n.value.includes("color-mix(") && !n.value.includes("color-mix(in oklab,"))
        throw n.error(n.value);
      decl.push([n.prop, n.value.replace(/\s+/g, " ")]);
      continue;
    }
    flush();
    if (n.type === "rule") {
      const sel = n.selector.trim().replace(/\s+/g, " ").replace(/\( /g, "(").replace(/ \)/g, ")");
      walk(
        n,
        parent
          ? postcss.list
              .comma(sel)
              .map((x) =>
                x.includes("&") ? x.replaceAll("&", `:is(${parent})`) : `:is(${parent}) ${x}`,
              )
              .join(",")
          : sel,
        conditions,
      );
    } else if (n.name === "import" && /^"\.\/(surfaces|swarms)\.css"$/.test(n.params))
      load(n.params.slice(1, -1));
    else if (n.name === "starting-style") walk(n, parent, [...conditions, "start"]);
    else if (
      ["media", "container"].includes(n.name) &&
      /^(?:swarms )?\((max-width: [\d.]+(px|rem)|prefers-reduced-motion: reduce)\)$/.test(n.params)
    )
      walk(n, parent, [...conditions, `${n.name} ${n.params}`]);
    else throw n.error(n.name);
  }
  flush();
}
function load(file) {
  walk(postcss.parse(readFileSync(dir + file, "utf8"), { from: dir + file }));
}
if (process.argv[2] === "--validate") {
  walk(postcss.parse(process.argv[3]));
  process.exit(0);
}
load("styles.css");
const dark = readFileSync(`${dir}theme.ts`, "utf8").split("const DARK_FALLBACK")[1].split("};")[0];
const colors = [...dark.matchAll(/\[([\d, ]+)\]/g)].map(
  (m) =>
    "#" +
    m[1]
      .split(",")
      .map((x) => Number(x).toString(16).padStart(2, "0"))
      .join(""),
);
if (colors.length !== 2) throw Error("DARK_FALLBACK changed");
const pulse = [];
const pr = postcss.parse(readFileSync(`${dir}../pr/styles.css`, "utf8"));
pr.walkAtRules("keyframes", (frame) => {
  if (frame.params !== "ghost-pulse") throw frame.error(frame.params);
  frame.each((stop) => {
    let opacity,
      steps = 1;
    stop.walkDecls((d) => {
      if (d.prop === "opacity") opacity = Number(d.value);
      else if (d.prop === "animation-timing-function")
        steps = Number(/^steps\((\d+)\)$/.exec(d.value)[1]);
      else throw d.error(d.prop);
    });
    for (const key of stop.selectors) pulse.push([Number(key.slice(0, -1)) / 100, opacity, steps]);
  });
});
pr.walkDecls("--animate-ghost-pulse", (d) =>
  walk(postcss.parse(`.animate-ghost-pulse{animation:${d.value}}`)),
);
const out =
  "// Code generated by compile.mjs. DO NOT EDIT.\npackage style\n\nconst sheet = `" +
  JSON.stringify({ rules: rules.sort((a, b) => a.score - b.score), colors, pulse }) +
  "`\n";
if (process.argv.includes("--check")) {
  if (readFileSync("compiled.go", "utf8") !== out) throw Error("run go generate in ui/style");
} else writeFileSync("compiled.go", out);
