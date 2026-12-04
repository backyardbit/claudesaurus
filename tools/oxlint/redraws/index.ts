import type { ESTree } from "@oxlint/plugins";
import { defineRule, eslintCompatPlugin } from "@oxlint/plugins";

const SLOWEST_MS = 1000;

function calledName({ callee }: ESTree.CallExpression) {
  if (callee.type === "Identifier") return callee.name;
  if (callee.type === "MemberExpression" && callee.property.type === "Identifier") {
    return callee.property.name;
  }
  return null;
}

function isSlowInterval({ arguments: [, delay] }: ESTree.CallExpression) {
  return delay?.type === "Literal" && Number(delay.value) >= SLOWEST_MS;
}

const noFastTimers = defineRule({
  meta: {
    type: "problem",
    docs: { description: "Disallow page timers that redraw more than once a second." },
    messages: {
      fast: "Each change on the page is drawn again in the terminal: use setInterval with a literal delay of at least 1000 ms.",
    },
  },
  create(context) {
    return {
      CallExpression(node) {
        const name = calledName(node);
        const fast =
          name === "requestAnimationFrame" ||
          name === "animate" ||
          (name === "setInterval" && !isSlowInterval(node));
        if (fast) context.report({ node, messageId: "fast" });
      },
    };
  },
});

export default eslintCompatPlugin({
  meta: { name: "redraws" },
  rules: { "no-fast-timers": noFastTimers },
});
