import type { Element, Root, RootContent } from "hast";

export function fenceIsOpen(block: string) {
  const lines = block.split("\n");
  const opener = /(`{3,}|~{3,})/.exec(lines[0] ?? "")?.[1];
  if (!opener) return false;
  if (lines.length < 2) return true;
  const closer = /^[\s>]*(`{3,}|~{3,})\s*$/.exec(lines.at(-1) ?? "")?.[1];
  return !closer || closer[0] !== opener[0] || closer.length < opener.length;
}

function lastPre(children: RootContent[]): Element | undefined {
  for (let i = children.length - 1; i >= 0; i -= 1) {
    const child = children[i];
    if (child?.type !== "element") continue;
    if (child.tagName === "pre") return child;
    const inner = lastPre(child.children);
    if (inner) return inner;
  }
  return undefined;
}

export function markOpenFence() {
  return (tree: Root, file: { value: unknown }) => {
    const source = String(file.value);
    const pre = lastPre(tree.children);
    const start = pre?.position?.start.offset;
    const end = pre?.position?.end.offset;
    if (!pre || start === undefined || end === undefined) return;
    if (source.slice(end).trim() === "" && fenceIsOpen(source.slice(start, end))) {
      pre.properties.dataFence = "open";
    }
  };
}
