import { z } from "zod";
import type { Ask, QuestionAnswer } from "../shared/protocol";

type FormAsk = Extract<Ask, { kind: "form" }>;
type Choice = { value: string; label: string; description: string | null; preview: string | null };
type Prompt = {
  text: string;
  header: string | null;
  multiple: boolean;
  typed: boolean;
  choices: Choice[];
};

const PREVIEW_KEY = "_claude/askUserQuestionOption";
const pickKey = (i: number) => `question_${i}`;
const typedKey = (i: number) => `question_${i}_custom`;

function ask(prompts: Prompt[], toolCallId: string | null, title: string | null): FormAsk {
  const single = prompts.length === 1;
  const properties = Object.fromEntries(
    prompts.flatMap((prompt, i) => {
      const label = { title: prompt.header, description: single ? null : prompt.text };
      const oneOf = prompt.choices.map((c) => ({
        const: c.value,
        title: c.label,
        description: c.description,
        _meta: c.preview === null ? null : { [PREVIEW_KEY]: { preview: c.preview } },
      }));
      const pick = prompt.multiple
        ? { ...label, type: "array", items: { anyOf: oneOf } }
        : { ...label, type: "string", oneOf };
      const typed = {
        type: "string",
        title: "Other",
        description: prompt.multiple
          ? "Type your own answer to add to your selection above (optional)."
          : "Type your own answer, or add a note to the option you chose above (optional).",
      };
      return [[pickKey(i), pick], ...(prompt.typed ? [[typedKey(i), typed]] : [])];
    }),
  );
  const message = title ?? (single ? (prompts[0]?.text ?? "") : "Please answer these questions.");
  return { kind: "form", toolCallId, message, form: { type: "object", properties } };
}

const ValuesSchema = z
  .union([z.string().transform((v) => [v]), z.array(z.string())])
  .catch([])
  .transform((vs) => vs.map((v) => v.trim()).filter(Boolean));

const accepted = (answer: QuestionAnswer) =>
  answer.action === "accept" ? (answer.content ?? {}) : null;

export const GROK_QUESTION_METHOD = "_x.ai/ask_user_question";
export const GrokQuestionSchema = z.object({
  toolCallId: z.string().nullish(),
  questions: z.array(
    z.object({
      question: z.string(),
      header: z.string().nullish(),
      multiSelect: z.boolean().nullish(),
      options: z.array(
        z.object({
          label: z.string(),
          description: z.string().nullish(),
          preview: z.string().nullish(),
        }),
      ),
    }),
  ),
});
export type GrokQuestion = z.infer<typeof GrokQuestionSchema>;

export function grokAsk(params: GrokQuestion): FormAsk {
  return ask(
    params.questions.map((q) => ({
      text: q.question,
      header: q.header ?? null,
      multiple: q.multiSelect === true,
      typed: true,
      choices: q.options.map((o) => ({
        value: o.label,
        label: o.label,
        description: o.description ?? null,
        preview: o.preview ?? null,
      })),
    })),
    params.toolCallId ?? null,
    null,
  );
}

export function grokReply(params: GrokQuestion, answer: QuestionAnswer) {
  if (answer.action === "cancel") return { outcome: "cancelled" };
  const content = accepted(answer);
  if (!content) return { outcome: "skip_interview" };
  const answers: Record<string, string> = {};
  const annotations: Record<string, { notes: string }> = {};
  params.questions.forEach((q, i) => {
    const chosen = ValuesSchema.parse(content[pickKey(i)]);
    const text = ValuesSchema.parse(content[typedKey(i)]).join(" ");
    if (q.multiSelect) {
      const all = text ? [...chosen, text] : chosen;
      if (all.length > 0) answers[q.question] = all.join(", ");
    } else if (chosen[0] !== undefined) {
      answers[q.question] = chosen[0];
      if (text) annotations[q.question] = { notes: text };
    } else if (text) {
      answers[q.question] = text;
    }
  });
  return Object.keys(answers).length === 0
    ? { outcome: "skip_interview" }
    : { outcome: "accepted", answers, annotations };
}

export const CURSOR_QUESTION_METHOD = "cursor/ask_question";
export const CursorQuestionSchema = z.object({
  toolCallId: z.string().nullish(),
  title: z.string().nullish(),
  questions: z.array(
    z.object({
      id: z.string(),
      prompt: z.string(),
      allowMultiple: z.boolean().nullish(),
      options: z.array(z.object({ id: z.string(), label: z.string() })),
    }),
  ),
});
export type CursorQuestion = z.infer<typeof CursorQuestionSchema>;

export function cursorAsk(params: CursorQuestion): FormAsk {
  return ask(
    params.questions.map((q) => ({
      text: q.prompt,
      header: null,
      multiple: q.allowMultiple === true,
      typed: false,
      choices: q.options.map((o) => ({
        value: o.id,
        label: o.label,
        description: null,
        preview: null,
      })),
    })),
    params.toolCallId ?? null,
    params.title ?? null,
  );
}

export function cursorReply(params: CursorQuestion, answer: QuestionAnswer) {
  if (answer.action === "cancel") return { outcome: { outcome: "cancelled" } };
  const content = accepted(answer);
  const answers = content
    ? params.questions.flatMap((q, i) => {
        const selectedOptionIds = ValuesSchema.parse(content[pickKey(i)]);
        return selectedOptionIds.length > 0 ? [{ questionId: q.id, selectedOptionIds }] : [];
      })
    : [];
  return answers.length === 0
    ? { outcome: { outcome: "skipped" } }
    : { outcome: { outcome: "answered", answers } };
}
