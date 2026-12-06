import { expect, test } from "vitest";
import type { QuestionForm } from "../../shared/protocol";
import { answerContent, formFields, initialValues, missingRequired } from "./Question";

const adapterAskForm: QuestionForm = {
  type: "object",
  properties: {
    question_0: {
      type: "string",
      title: "Database",
      description: "Which database?",
      oneOf: [
        { const: "Postgres", title: "Postgres", description: "Relational" },
        {
          const: "SQLite",
          title: "SQLite",
          _meta: { "_claude/askUserQuestionOption": { preview: "`file.db`" } },
        },
      ],
    },
    question_0_custom: {
      type: "string",
      title: "Other",
      description: "Type your own answer, or add a note to the option you chose above (optional).",
    },
    question_1: {
      type: "array",
      title: "Extras",
      description: "Which extras?",
      items: {
        anyOf: [
          { const: "Redis", title: "Redis" },
          { const: "Kafka", title: "Kafka" },
        ],
      },
    },
    question_1_custom: { type: "string", title: "Other" },
  },
};

test("reads AskUserQuestion's form as a choice and an Other box per question", () => {
  const fields = formFields(adapterAskForm);
  expect(fields.map((field) => [field.key, field.kind])).toEqual([
    ["question_0", "choice"],
    ["question_0_custom", "text"],
    ["question_1", "choice"],
    ["question_1_custom", "text"],
  ]);
  expect(fields[0]).toMatchObject({
    title: "Database",
    description: "Which database?",
    multiple: false,
    choices: [
      { value: "Postgres", title: "Postgres", description: "Relational", preview: null },
      { value: "SQLite", title: "SQLite", description: null, preview: "`file.db`" },
    ],
  });
  expect(fields[2]).toMatchObject({
    multiple: true,
    choices: [{ value: "Redis" }, { value: "Kafka" }],
  });
});

test("answers with the picks and typed text, leaving blanks out", () => {
  const fields = formFields(adapterAskForm);
  const content = answerContent(fields, {
    question_0: ["SQLite"],
    question_0_custom: ["  in memory  "],
    question_1: [],
    question_1_custom: [""],
  });
  expect(content).toEqual({ question_0: "SQLite", question_0_custom: "in memory" });
});

test("reads Codex's secret answers as hidden text", () => {
  const form: QuestionForm = {
    type: "object",
    properties: {
      token: { type: "string", title: "API token", _meta: { codex: { isSecret: true } } },
      name: { type: "string", title: "Name" },
    },
  };
  expect(formFields(form).map((field) => field.kind === "text" && field.secret)).toEqual([
    true,
    false,
  ]);
});

test("reads plain enums, numbers and booleans, with their defaults", () => {
  const form: QuestionForm = {
    type: "object",
    properties: {
      size: { type: "string", enum: ["small", "large"], default: "small" },
      count: { type: "integer", default: 3 },
      ratio: { type: "number" },
      confirm: { type: "boolean", title: "Sure?", default: false },
      tags: { type: "array", items: { type: "string", enum: ["a", "b"] }, default: ["b"] },
      future: { type: "_custom" },
    },
    required: ["ratio"],
  };
  const fields = formFields(form);
  expect(fields.map((field) => field.kind)).toEqual([
    "choice",
    "number",
    "number",
    "boolean",
    "choice",
  ]);
  const values = initialValues(fields);
  expect(values).toEqual({ size: ["small"], count: ["3"], ratio: [], confirm: [], tags: ["b"] });
  expect(missingRequired(form, fields, values)).toBe(true);
  const answered = { ...values, count: ["4.7"], ratio: ["0.5"] };
  expect(missingRequired(form, fields, answered)).toBe(false);
  expect(answerContent(fields, answered)).toEqual({
    size: "small",
    count: 4,
    ratio: 0.5,
    confirm: false,
    tags: ["b"],
  });
});
