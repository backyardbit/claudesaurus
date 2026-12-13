import { expect, test } from "vitest";
import { accountLabel } from "./agent";

test.each([
  ["ChatGPT Prolite", "ChatGPT Pro 100"],
  ["ChatGPT Pro", "ChatGPT Pro 200"],
  ["ChatGPT Promax", "ChatGPT Pro 500"],
  ["ChatGPT Plus", "ChatGPT Plus"],
  ["ChatGPT Pro 100", "ChatGPT Pro 100"],
  ["ChatGPT Future", "ChatGPT Future"],
  ["OpenAI API key", "OpenAI API key"],
  ["Claude Pro", "Claude Pro"],
])("displays the account label %s as %s", (label, expected) => {
  expect(accountLabel(label)).toBe(expected);
});
