import type { Token } from "./syntax";

export function codeSlices(source: string) {
  const slices: { offset: number; text: string }[] = [];
  let offset = 0;
  let lines = 0;
  for (let i = 0; i < source.length; i++) {
    if (source[i] !== "\n" || ++lines < 40) continue;
    slices.push({ offset, text: source.slice(offset, i + 1) });
    lines = 0;
    offset = i + 1;
  }
  if (offset < source.length) slices.push({ offset, text: source.slice(offset) });
  return slices;
}

export function sliceTokens(slices: ReturnType<typeof codeSlices>, tokens: Token[]) {
  let cursor = 0;
  return slices.map(({ offset, text }) => {
    const result: Token[] = [];
    const limit = offset + text.length;
    while (cursor < tokens.length) {
      const token = tokens[cursor];
      if (!token || token[0] >= limit) break;
      const [start, end, color] = token;
      result.push([Math.max(0, start - offset), Math.min(limit, end) - offset, color]);
      if (end > limit) break;
      cursor++;
    }
    return result;
  });
}
