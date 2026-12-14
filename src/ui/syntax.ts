import type { RootContent } from "hast";
import { common, createLowlight } from "lowlight";

const parser = createLowlight(common);
const colors = new Map<string, string>();
for (const [color, names] of Object.entries({
  comment: "comment quote",
  keyword: "keyword selector-tag literal",
  type: "type built_in",
  string: "string regexp addition attr",
  number: "number symbol meta variable template-variable",
  title: "title section name selector-id selector-class",
  deletion: "deletion",
})) {
  for (const name of names.split(" ")) colors.set(`hljs-${name}`, color);
}

export type Token = [start: number, end: number, color: string];

export function tokens(language: string, source: string) {
  const result: Token[] = [];
  if (!parser.registered(language)) return result;
  let offset = 0;
  function visit(node: RootContent, inherited?: string) {
    if (node.type === "text") {
      const end = offset + node.value.length;
      if (inherited && end > offset) result.push([offset, end, inherited]);
      offset = end;
    } else if (node.type === "element") {
      const classes = node.properties.className;
      const color = Array.isArray(classes)
        ? classes.map((c) => colors.get(String(c))).find(Boolean)
        : undefined;
      for (const child of node.children) visit(child, color ?? inherited);
    }
  }
  for (const node of parser.highlight(language, source).children) visit(node);
  return result;
}
