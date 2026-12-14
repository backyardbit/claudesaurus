const CODE = /(```[\s\S]*?(?:```|$)|~~~[\s\S]*?(?:~~~|$)|`[^`\n]*`)/g;
const MONEY = /\$(?=\d[\d,.]*[kKmMbB]?(?:[\s.,;:!?)\]]|$))/g;
const displayBlock = (body: string) => `$$\n${body.trim()}\n$$`;

function escapeMoney(line: string) {
  return line.replace(MONEY, (dollar, offset: number) => {
    const closing = line.indexOf("$", offset + 1);
    return closing !== -1 && !/\d/.test(line[closing + 1] ?? "") ? dollar : "\\$";
  });
}

function normalizeProse(prose: string) {
  return prose
    .split("\n")
    .map(escapeMoney)
    .join("\n")
    .replace(/\\\[([\s\S]+?)\\\]/g, (_, body: string) => `\n${displayBlock(body)}\n`)
    .replace(/\\\(([\s\S]+?)\\\)/g, (_, body: string) => `$${body.trim()}$`)
    .replace(/^[ \t]*\$\$(.+?)\$\$[ \t]*$/gm, (_, body: string) => displayBlock(body));
}

export function hasMath(text: string) {
  return text.includes("$") || text.includes("\\[") || text.includes("\\(");
}

export function normalizeMath(text: string) {
  if (!hasMath(text)) return text;
  return text
    .split(CODE)
    .map((part, i) => (i % 2 === 1 ? part : normalizeProse(part)))
    .join("");
}
