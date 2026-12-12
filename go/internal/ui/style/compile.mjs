import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";

const require = createRequire(import.meta.url);
const postcss = createRequire(require.resolve("vite"))("postcss");
const dir = fileURLToPath(new URL("../../../../src/ui/", import.meta.url));
const allowed = new Set(
  `--accent --animate-ghost-pulse --at --background --bg --blue --claude --code-background
--code-foreground --color-accent --color-accent-foreground --color-background --color-border
--color-card --color-destructive --color-destructive-foreground --color-error --color-foreground
--color-info --color-info-foreground --color-input --color-muted --color-muted-foreground
--color-placeholder --color-popover --color-popover-foreground --color-primary
--color-primary-foreground --color-ring --color-secondary --color-success --color-warning
--column --context-color --context-fraction --control-radius --destructive --diffs-font-family
--diffs-header-font-family --effort-color --effort-fraction --eggshell --error
--error-foreground --eye --faint --fg --font-mono --font-sans --foreground --green --hover
--info-foreground --line --logo --mine --mine-fg --mono --muted --muted-foreground --panel-width
--primary --radius --radius-2xl --radius-lg --radius-md --radius-sm --red --sans --skin-dark
--skin-light --span --status --stop --success --success-foreground --thumb --well --yellow
-webkit-box-orient -webkit-font-smoothing -webkit-line-clamp align-items align-self animation
animation-timing-function appearance background background-clip border border-bottom
border-bottom-color border-bottom-width border-collapse border-color border-left border-radius
border-right border-top bottom box-shadow box-sizing color color-scheme column-gap container
container-type content cursor display fill flex flex-basis flex-direction flex-shrink flex-wrap
font font-family font-size font-style font-variant-numeric font-weight gap grid-row grid-column
grid-template-columns height inset justify-content left letter-spacing line-height list-style
margin margin-bottom margin-left margin-right margin-top mask max-height max-width min-height
min-width opacity outline outline-offset overflow overflow-wrap overflow-x overflow-y padding
padding-block padding-bottom padding-left padding-right padding-top place-items pointer-events
position resize right row-gap scrollbar-width stroke stroke-dasharray stroke-linecap
stroke-linejoin stroke-width tab-size text-align text-decoration text-overflow
text-underline-offset top transform transform-origin transition transition-delay user-select
vertical-align visibility white-space width word-break z-index`.split(/\s+/),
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
  "grid-row": "2 3",
  display: "contents block inline inline-block flex inline-flex grid inline-grid none -webkit-box",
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
          !/^(var|color-mix|calc|min|max|minmax|fit-content|rotate|translate[XY]?|skew|linear-gradient|steps|oklch|url)$/.test(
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
        n.value !== "auto minmax(0, 1fr) auto" &&
        n.value !== "auto minmax(0, 1fr) fit-content(40%) auto" &&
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

// The Vite output includes imported surfaces, Tailwind utilities and preflight.
// Keep each page separate from the strict chat selector program.
if (process.argv.includes("--pages")) {
  const pages = [];
  for (const page of ["pr", "projects"]) {
    const assets = dir + "../../" + "dist/" + page + "/assets/";
    const files = readdirSync(assets)
      .filter((name) => name.endsWith(".css"))
      .sort();
    if (!files.length) throw Error("pnpm build must precede --pages");
    const css = files.map((file) => readFileSync(assets + file, "utf8")).join("\n");
    function collect(node, parent = "", conditions = [], shadow = false) {
      const decl = [];
      for (const n of node.nodes ?? []) {
        if (n.type === "decl") {
          let value = n.value.replace(/\s+/g, " ");
          if (n.prop === "font-size" && value === "inherit") continue;
          if (n.prop.endsWith("-inline") && ["padding-inline", "margin-inline"].includes(n.prop)) {
            for (const side of ["left", "right"])
              decl.push([n.prop.replace("inline", side), value]);
          } else if (n.prop === "border-width") decl.push(["border", value + " solid var(--line)"]);
          else if (n.prop.startsWith("--") || allowed.has(n.prop) || n.prop === "background-color")
            decl.push([n.prop, value]);
        } else if (n.type === "rule") {
          for (let selector of n.selectors) {
            selector = selector
              .trim()
              .replaceAll(":where(", ":is(")
              .replaceAll(":host", shadow ? ".pierre" : ":root");
            if (parent)
              selector = selector.includes("&")
                ? selector.replaceAll("&", parent)
                : parent + " " + selector;
            collect(n, selector, conditions, shadow);
          }
        } else if (n.type === "atrule") {
          if (["layer", "supports"].includes(n.name)) collect(n, parent, conditions, shadow);
          else if (n.name === "media" && /^\(max-width:\s*[\d.]+(rem|px)\)$/.test(n.params))
            collect(n, parent, [...conditions, "media " + n.params.replace(/:\s*/, ": ")], shadow);
        }
      }
      if (!parent || !decl.length) return;
      const escaped = [];
      const plain = parent.replace(/\\(.)/g, (_, c) => "ESC" + (escaped.push(c) - 1) + "END");
      let list;
      try {
        list = selectors(plain);
      } catch {
        return;
      }
      for (const rule of list) {
        const tests = JSON.parse(
          JSON.stringify(rule.tests).replace(/ESC(\d+)END/g, (_, i) => escaped[i]),
        );
        if (shadow && !parent.includes(".pierre")) tests.push({ op: " " }, { op: ".pierre" });
        pages.push({ page, score: rule.score, tests, conditions, decl });
      }
    }
    collect(postcss.parse(css));
    if (page === "pr") {
      const pierre = readFileSync(dir + "../../node_modules/@pierre/diffs/dist/style.js", "utf8");
      const base = JSON.parse(pierre.match(/var style_default = (.*);/)[1]);
      const adapter = readFileSync(dir + "../pr/components/diffs/StyledDiffCodeView.tsx", "utf8")
        .split("DIFF_VIEW_UNSAFE_CSS = `")[1]
        .split("`")[0];
      collect(postcss.parse(base + "\n" + adapter), "", [], true);
    }
  }
  const data = JSON.stringify(pages.sort((a, b) => a.score - b.score)).replaceAll("`", "\\u0060");
  writeFileSync(
    "pages_generated.go",
    "// Code generated by compile.mjs --pages. DO NOT EDIT.\npackage style\n\nconst pages = `" +
      data +
      "`\n",
  );
}
