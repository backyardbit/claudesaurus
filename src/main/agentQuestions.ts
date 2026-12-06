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

function pickKey(index: number) {
  return `question_${index}`;
}

function typedKey(index: number) {
  return `question_${index}_custom`;
}

function choiceSchema(choice: Choice) {
  return {
    const: choice.value,
    title: choice.label,
    description: choice.description,
    _meta: choice.preview === null ? null : { [PREVIEW_KEY]: { preview: choice.preview } },
  };
}

function ask(prompts: Prompt[], toolCallId: string | null, title: string | null): FormAsk {
  const single = prompts.length === 1;
  const properties = Object.fromEntries(
    prompts.flatMap((prompt, index) => {
      const label = { title: prompt.header, description: single ? null : prompt.text };
      const oneOf = prompt.choices.map(choiceSchema);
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
      return [[pickKey(index), pick], ...(prompt.typed ? [[typedKey(index), typed]] : [])];
    }),
  );
  const message = title ?? (single ? (prompts[0]?.text ?? "") : "Please answer these questions.");
  return { kind: "form", toolCallId, message, form: { type: "object", properties } };
}

const ValuesSchema = z
  .union([z.string().transform((value) => [value]), z.array(z.string())])
  .catch([])
  .transform((values) => values.map((value) => value.trim()).filter((value) => value !== ""));

function accepted(answer: QuestionAnswer) {
  return answer.action === "accept" ? (answer.content ?? {}) : null;
}

function picks(content: NonNullable<ReturnType<typeof accepted>>, index: number) {
  return ValuesSchema.parse(content[pickKey(index)]);
}

function typed(content: NonNullable<ReturnType<typeof accepted>>, index: number) {
  return ValuesSchema.parse(content[typedKey(index)]).join(" ");
}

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
  const prompts = params.questions.map((question) => ({
    text: question.question,
    header: question.header ?? null,
    multiple: question.multiSelect === true,
    typed: true,
    choices: question.options.map((option) => ({
      value: option.label,
      label: option.label,
      description: option.description ?? null,
      preview: option.preview ?? null,
    })),
  }));
  return ask(prompts, params.toolCallId ?? null, null);
}

export function grokReply(params: GrokQuestion, answer: QuestionAnswer) {
  if (answer.action === "cancel") return { outcome: "cancelled" };
  const content = accepted(answer);
  if (!content) return { outcome: "skip_interview" };
  const answers: Record<string, string> = {};
  const annotations: Record<string, { notes: string }> = {};
  params.questions.forEach((question, index) => {
    const chosen = picks(content, index);
    const text = typed(content, index);
    if (question.multiSelect) {
      const all = text === "" ? chosen : [...chosen, text];
      if (all.length > 0) answers[question.question] = all.join(", ");
      return;
    }
    const [pick] = chosen;
    if (pick === undefined) {
      if (text !== "") answers[question.question] = text;
      return;
    }
    answers[question.question] = pick;
    if (text !== "") annotations[question.question] = { notes: text };
  });
  if (Object.keys(answers).length === 0) return { outcome: "skip_interview" };
  return { outcome: "accepted", answers, annotations };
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
  const prompts = params.questions.map((question) => ({
    text: question.prompt,
    header: null,
    multiple: question.allowMultiple === true,
    typed: false,
    choices: question.options.map((option) => ({
      value: option.id,
      label: option.label,
      description: null,
      preview: null,
    })),
  }));
  return ask(prompts, params.toolCallId ?? null, params.title ?? null);
}

export function cursorReply(params: CursorQuestion, answer: QuestionAnswer) {
  if (answer.action === "cancel") return { outcome: { outcome: "cancelled" } };
  const content = accepted(answer);
  const answers = content
    ? params.questions.flatMap((question, index) => {
        const selectedOptionIds = picks(content, index);
        return selectedOptionIds.length > 0 ? [{ questionId: question.id, selectedOptionIds }] : [];
      })
    : [];
  if (answers.length === 0) return { outcome: { outcome: "skipped" } };
  return { outcome: { outcome: "answered", answers } };
}
