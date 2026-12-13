const marker = /^(`{3,}|~{3,})\s*([\w+-]*)\s*$/;
const start = /^(?:#{1,6}|[-*+]) $/;
const possible = /^(?:#{1,6}|[-*+]|[`~]{1,2}|(?:`{3,}|~{3,})[\w+ -]*)$/;
const reset = "\x1b[0m";
const code = "\x1b[36m";

export function createMarkdown() {
  let leading = true;
  let prefix = "";
  let fence = "";
  let preview = false;
  let bold = false;
  let inline = false;
  let star = false;
  let heading = false;

  function push(chunk: string, end = false) {
    let out = "";
    const style = () => (heading || bold ? "\x1b[1m" : "") + (fence || inline ? code : "");
    function literal(text: string) {
      if (preview) return;
      if (fence) {
        out += text;
        return;
      }
      for (const ch of text) {
        if (star) {
          star = false;
          if (ch === "*") {
            bold = !bold;
            out += reset + style();
            continue;
          }
          out += "*";
        }
        if (ch === "*" && !inline) star = true;
        else if (ch === "`") {
          inline = !inline;
          out += reset + style();
        } else out += ch;
      }
    }
    function newline() {
      const match = marker.exec(prefix);
      if (match?.[1] && !fence) {
        fence = match[1];
        const language = (match[2] ?? "").toLowerCase();
        preview = language === "html" || language === "svg";
        out += preview
          ? `\x1b[36m▸  ${language.toUpperCase()} preview · Open Chat with Tab${reset}`
          : `\x1b[2m${language || "Code"}${reset}`;
      } else if (fence && prefix.trimEnd() === fence) {
        fence = "";
        preview = false;
      } else {
        literal(prefix);
      }
      if (star) {
        out += "*";
        star = false;
      }
      prefix = "";
      leading = true;
      inline = false;
      heading = false;
      if (!preview) out += `${reset}\n${style()}`;
    }
    for (const ch of chunk) {
      if (ch === "\n") {
        newline();
        continue;
      }
      if (leading) {
        prefix += ch;
        if (prefix.length < 96 && possible.test(prefix)) continue;
        leading = false;
        if (!fence && start.test(prefix)) {
          if (prefix.startsWith("#")) {
            heading = true;
            out += style();
          } else out += "•  ";
        } else literal(prefix);
        prefix = "";
      } else literal(ch);
    }
    if (end) {
      literal(prefix);
      if (star) out += "*";
      out += reset;
    }
    return out;
  }
  return push;
}
