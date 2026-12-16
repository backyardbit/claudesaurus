import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { advanceSplitState, Markdown, splitStreamingBlocks } from "./components/Markdown";
import { fenceIsOpen } from "./fence";
import { createStore, installStore } from "./store";

installStore(createStore({ send: () => {}, subscribe: () => () => {} }));

function render(text: string, streaming: boolean) {
  return renderToStaticMarkup(createElement(Markdown, { text, streaming }));
}

test("a fence is open until a closer at least as long as its opener", () => {
  expect(fenceIsOpen("```html")).toBe(true);
  expect(fenceIsOpen("```html\n<div>")).toBe(true);
  expect(fenceIsOpen("```html\n<div>\n```")).toBe(false);
  expect(fenceIsOpen("````html\n<div>\n```")).toBe(true);
  expect(fenceIsOpen("```html\n<div>\n~~~")).toBe(true);
  expect(fenceIsOpen("> ```html\n> <div>\n> ```")).toBe(false);
  expect(fenceIsOpen("    indented code")).toBe(false);
});

test("an HTML block still being written shows a placeholder, not its source", () => {
  const page = render("Here:\n\n```html\n<h1>Hi</h1>\n<p>there", true);
  expect(page).toContain("Writing HTML…");
  expect(page).toContain("2 lines");
  expect(page).not.toContain("&lt;h1&gt;");
});

test("an HTML block renders once its fence closes, while the message streams on", () => {
  const page = render("```html\n<h1>Hi</h1>\n```\n\nAnd more text", true);
  expect(page).toContain("<iframe");
  expect(page).not.toContain("Writing HTML…");
  expect(render("```html\n<h1>Hi</h1>\n```", true)).toContain("<iframe");
});

test("only the last block can still be open", () => {
  const page = render("```svg\n<svg></svg>\n```\n\n```html\n<p>", true);
  expect(page).toContain("SVG preview");
  expect(page).toContain("Writing HTML…");
});

test("a finished message renders a block even if its fence never closed", () => {
  expect(render("```html\n<h1>Hi</h1>", false)).toContain("<iframe");
});

test("a block inside a list is tracked too", () => {
  expect(render("- item\n\n  ```html\n  <p>", true)).toContain("Writing HTML…");
  expect(render("- item\n\n  ```html\n  <p>\n  ```", true)).toContain("<iframe");
});

test("large finished blocks keep escaped source intact across coarse line groups", () => {
  const code = 'const element = "<button>";\n'.repeat(600);
  const page = render(`\`\`\`js\n${code}\`\`\``, false);
  const group = "const element = &quot;&lt;button&gt;&quot;;\n".repeat(40);
  expect(page).toContain(`<span>${group}</span>`.repeat(15));
  expect(page).not.toContain("<button>");
});

test("raw HTML is still sanitized alongside ordinary Markdown", () => {
  const page = render('**safe** <b onclick="alert(1)">text</b><script>alert(2)</script>', false);
  expect(page).toContain("<strong>safe</strong> <b>text</b>");
  expect(page).not.toContain("alert");
});

test("inline HTML has no code card or permanent toolbar and keeps scripts isolated", () => {
  const page = render("Before\n\n```html\n<button>Try it</button>\n```\n\nAfter", false);
  expect(page).toContain('class="inline-html"');
  expect(page).toContain('sandbox="allow-scripts allow-forms"');
  expect(page).toContain('aria-label="Show source"');
  expect(page).toContain('aria-label="Open full screen"');
  expect(page).not.toContain('class="code-block"');
  expect(page).not.toContain('class="code-header"');
  expect(page).not.toContain(">Rendered<");
  expect(page).toContain("<p>After</p>");
  expect(render("```js\nconst a = 1;\n```", false)).toContain('class="code-header"');
});

test("streaming prose matches the complete document across paragraph boundaries", () => {
  const prose =
    "With **emphasis** and `inline code` plus a second line.\nMore words here. \n\n".repeat(25);
  for (const message of [
    prose,
    `${prose}Partial **last`,
    `${prose}# Heading`,
    `[link][ref]\n\n${prose}[ref]: https://example.org`,
    `${prose}$x$`,
  ]) {
    expect(render(message, true)).toBe(render(message, false));
  }
});

test("streaming code retains the Markdown parser's whitespace and escaping", () => {
  for (const code of ["", "\n", "x", "x\n", "x\n\n", "\tif (a < b) return '&';", "x\n```\nmore"]) {
    const message = `\`\`\`ts\n${code}`;
    expect(render(message, true)).toBe(render(message, false));
  }
});

test("streaming mixed Markdown splits headings, lists, links and code blocks without changing HTML", () => {
  const rich = [
    "## Summary",
    "",
    "Updated [the module](https://example.com) with **two changes**:",
    "",
    "- First item with `code`",
    "- Second item",
    "",
    "```ts",
    "export const x = 1;",
    "```",
    "",
    "### Follow-up",
    "",
    "A concluding paragraph with $x^2$ math.",
  ].join("\n");
  expect(splitStreamingBlocks(rich)?.length).toBeGreaterThanOrEqual(5);
  expect(render(rich, true)).toBe(render(rich, false));

  const trailingOpen = `${rich}\n\n\`\`\`ts\nconst y = 2;\n`;
  expect(render(trailingOpen, true)).toBe(render(trailingOpen, false));

  const looseList = "1. First\n\n   continued paragraph\n\n2. Second\n\nAfter list.";
  expect(render(looseList, true)).toBe(render(looseList, false));
});

test("incremental streaming block splitting matches full splitting at every prefix", () => {
  const samples = [
    [
      "## Summary",
      "",
      "First paragraph with **bold** and `code`.",
      "",
      "- item one",
      "",
      "  continued item",
      "- item two",
      "",
      "```ts",
      "const a = 1;",
      "```",
      "",
      "Final paragraph.",
    ].join("\n"),
    "Para 1\n\nPara 2\n\n[ref]: https://example.com\n\nPara 3",
    "Para 1\n\nPara 2<!-- comment -->\n\nPara 3",
  ];
  for (const sample of samples) {
    let state = null;
    for (let i = 1; i <= sample.length; i += 3) {
      const prefix = sample.slice(0, i);
      state = advanceSplitState(state, prefix);
      expect(state.blocks).toEqual(splitStreamingBlocks(prefix));
    }
    state = advanceSplitState(state, sample);
    expect(state.blocks).toEqual(splitStreamingBlocks(sample));
  }
});

test("GFM constructs still render with the fast-path plugin selection", () => {
  expect(render("~~gone~~", false)).toContain("<del>gone</del>");
  expect(render("| a | b |\n| - | - |\n| 1 | 2 |", false)).toContain("<table>");
  expect(render("- [x] done\n- [ ] todo", false)).toContain('type="checkbox"');
  expect(render("Visit https://example.com or www.example.org", false)).toContain("<a ");
});
