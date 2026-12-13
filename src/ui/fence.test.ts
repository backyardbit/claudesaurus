import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { Markdown } from "./components/Markdown";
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

test("source remains one escaped text run even in a large finished block", () => {
  const code = 'const element = "<button>";\n'.repeat(600);
  const page = render(`\`\`\`js\n${code}\`\`\``, false);
  expect(page).toContain("const element = &quot;&lt;button&gt;&quot;;\n".repeat(600));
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
