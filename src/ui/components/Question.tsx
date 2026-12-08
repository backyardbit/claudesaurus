import type { ElicitationContentValue } from "@agentclientprotocol/sdk";
import {
  Circle,
  CircleDot,
  ExternalLink,
  MessageCircleQuestionMark,
  Square,
  SquareCheck,
} from "lucide-react";
import { useState } from "react";
import { z } from "zod";
import type { QuestionForm, Question as QuestionRequest } from "../../shared/protocol";
import { useActions, useAppState } from "../store";
import { Markdown } from "./Markdown";

type Choice = { value: string; title: string; description: string | null; preview: string | null };
type Label = { key: string; title: string | null; description: string | null };

export type Field = Label & { initial: string[] } & (
    | { kind: "choice"; choices: Choice[]; multiple: boolean }
    | { kind: "text"; secret: boolean }
    | { kind: "number"; integer: boolean }
    | { kind: "boolean" }
  );

export type Values = Readonly<Record<string, string[]>>;

const ON = "on";

const OptionSchema = z.object({
  const: z.string(),
  title: z.string().nullish(),
  description: z.string().nullish(),
  _meta: z
    .object({ "_claude/askUserQuestionOption": z.object({ preview: z.string() }).optional() })
    .nullish(),
});

const PropertySchema = z.object({
  type: z.string(),
  title: z.string().nullish(),
  description: z.string().nullish(),
  enum: z.array(z.string()).nullish(),
  oneOf: z.array(OptionSchema).nullish(),
  items: z
    .object({ enum: z.array(z.string()).nullish(), anyOf: z.array(OptionSchema).nullish() })
    .nullish(),
  default: z
    .union([
      z.string().transform((v) => [v]),
      z.number().transform((v) => [String(v)]),
      z.boolean().transform((v) => (v ? [ON] : [])),
      z.array(z.string()),
    ])
    .catch([]),
  _meta: z.object({ codex: z.object({ isSecret: z.boolean().optional() }).optional() }).nullish(),
});

function choices(
  titled: z.infer<typeof OptionSchema>[] | null | undefined,
  plain?: string[] | null,
): Choice[] {
  return titled
    ? titled.map((o) => ({
        value: o.const,
        title: o.title ?? o.const,
        description: o.description ?? null,
        preview: o._meta?.["_claude/askUserQuestionOption"]?.preview ?? null,
      }))
    : (plain ?? []).map((value) => ({ value, title: value, description: null, preview: null }));
}

function field(key: string, p: z.infer<typeof PropertySchema>): Field | null {
  const base = {
    key,
    title: p.title ?? null,
    description: p.description ?? null,
    initial: p.default,
  };
  switch (p.type) {
    case "string":
      return p.oneOf || p.enum
        ? { ...base, kind: "choice", choices: choices(p.oneOf, p.enum), multiple: false }
        : { ...base, kind: "text", secret: p._meta?.codex?.isSecret === true };
    case "array":
      return {
        ...base,
        kind: "choice",
        choices: choices(p.items?.anyOf, p.items?.enum),
        multiple: true,
      };
    case "number":
    case "integer":
      return { ...base, kind: "number", integer: p.type === "integer" };
    case "boolean":
      return { ...base, kind: "boolean" };
    default:
      return null;
  }
}

export function formFields(form: QuestionForm): Field[] {
  return Object.entries(form.properties ?? {}).flatMap(([key, raw]) => {
    const parsed = PropertySchema.safeParse(raw);
    const entry = parsed.success ? field(key, parsed.data) : null;
    return entry ? [entry] : [];
  });
}

export const initialValues = (fields: Field[]) =>
  Object.fromEntries(fields.map((f) => [f.key, f.initial]));

function contentValue(entry: Field, value: string[]): ElicitationContentValue | null {
  const text = value.join("").trim();
  switch (entry.kind) {
    case "boolean":
      return value.length > 0;
    case "choice":
      return value.length === 0 ? null : entry.multiple ? value : (value[0] ?? null);
    case "text":
      return text === "" ? null : text;
    case "number": {
      const num = Number(text);
      return text === "" || !Number.isFinite(num) ? null : entry.integer ? Math.trunc(num) : num;
    }
  }
}

export function answerContent(fields: Field[], values: Values) {
  return Object.fromEntries(
    fields.flatMap((f) => {
      const answer = contentValue(f, values[f.key] ?? []);
      return answer === null ? [] : [[f.key, answer]];
    }),
  );
}

export function missingRequired(form: QuestionForm, fields: Field[], values: Values) {
  return fields.some(
    (f) => form.required?.includes(f.key) && contentValue(f, values[f.key] ?? []) === null,
  );
}

function ToggleChoice({
  on,
  multiple,
  title,
  description,
  onClick,
}: {
  on: boolean;
  multiple: boolean;
  title: string;
  description?: string | null;
  onClick(): void;
}) {
  const Icon = multiple ? (on ? SquareCheck : Square) : on ? CircleDot : Circle;
  return (
    <button
      type="button"
      className={on ? "question-choice on" : "question-choice"}
      aria-pressed={on}
      onClick={onClick}
    >
      <Icon size={15} />
      {description !== undefined ? (
        <span>
          <span className="question-choice-title">{title}</span>
          {description && <span className="dim">{description}</span>}
        </span>
      ) : (
        <span className="question-choice-title">{title}</span>
      )}
    </button>
  );
}

function FieldView({
  field: entry,
  value,
  set,
  submit,
}: {
  field: Field;
  value: string[];
  set(value: string[]): void;
  submit(): void;
}) {
  if (entry.kind === "choice") {
    const preview = entry.choices.find((c) => value.includes(c.value))?.preview ?? null;
    const toggle = (v: string) => {
      const on = value.includes(v);
      set(entry.multiple ? (on ? value.filter((x) => x !== v) : [...value, v]) : on ? [] : [v]);
    };
    return (
      <>
        <div className="question-choices">
          {entry.choices.map((c) => (
            <ToggleChoice
              key={c.value}
              on={value.includes(c.value)}
              multiple={entry.multiple}
              title={c.title}
              description={c.description}
              onClick={() => toggle(c.value)}
            />
          ))}
        </div>
        {preview && (
          <div className="question-preview">
            <Markdown text={preview} />
          </div>
        )}
      </>
    );
  }
  if (entry.kind === "boolean") {
    const on = value.length > 0;
    return (
      <ToggleChoice
        on={on}
        multiple
        title={entry.title ?? entry.key}
        onClick={() => set(on ? [] : [ON])}
      />
    );
  }
  return (
    <input
      className="question-input"
      type={entry.kind === "number" ? "number" : entry.secret ? "password" : "text"}
      step={entry.kind === "number" && entry.integer ? 1 : undefined}
      placeholder={entry.description ?? ""}
      value={value[0] ?? ""}
      onChange={(e) => set([e.target.value])}
      onKeyDown={(e) => {
        if (e.key === "Enter" && !e.nativeEvent.isComposing) submit();
      }}
    />
  );
}

export function Question({ question }: { question: QuestionRequest }) {
  const actions = useActions();
  const agentName = useAppState((s) => s.agent?.name ?? "The agent");
  const fields = question.kind === "form" ? formFields(question.form) : [];
  const [values, setValues] = useState<Values>(() => initialValues(fields));
  const [opened, setOpened] = useState(false);

  if (question.kind === "link") {
    return (
      <div className="permission question">
        <div className="permission-title">
          <ExternalLink size={15} />
          <span>{question.message || `${agentName} asks you to open a link`}</span>
        </div>
        <div className="question-link">{question.url}</div>
        {opened && (
          <div className="dim">
            Finish in your browser. This closes once {agentName} sees you're done.
          </div>
        )}
        <div className="permission-options">
          {opened ? (
            <button
              type="button"
              className="button"
              onClick={() => actions.answerQuestion(question.requestId, { action: "cancel" })}
            >
              Dismiss
            </button>
          ) : (
            <>
              <button
                type="button"
                className="button primary"
                onClick={() => {
                  setOpened(true);
                  actions.answerQuestion(question.requestId, { action: "accept" });
                }}
              >
                Open in browser
              </button>
              <button
                type="button"
                className="button"
                onClick={() => actions.answerQuestion(question.requestId, { action: "decline" })}
              >
                Not now
              </button>
            </>
          )}
        </div>
      </div>
    );
  }

  const blocked = missingRequired(question.form, fields, values);
  function submit() {
    if (blocked) return;
    actions.answerQuestion(question.requestId, {
      action: "accept",
      content: answerContent(fields, values),
    });
  }

  return (
    <div className="permission question">
      <div className="permission-title">
        <MessageCircleQuestionMark size={15} />
        <span>{question.message || `${agentName} has a question`}</span>
      </div>
      {fields.map((entry) => (
        <div className="question-field" key={entry.key}>
          {entry.kind !== "boolean" && (entry.title || entry.description) && (
            <div className="question-label">
              {entry.title && <span className="question-header">{entry.title}</span>}
              {entry.kind === "choice" && entry.description && (
                <span className="dim">{entry.description}</span>
              )}
            </div>
          )}
          <FieldView
            field={entry}
            value={values[entry.key] ?? []}
            set={(v) => setValues((c) => ({ ...c, [entry.key]: v }))}
            submit={submit}
          />
        </div>
      ))}
      <div className="permission-options">
        <button type="button" className="button primary" disabled={blocked} onClick={submit}>
          Submit
        </button>
        <button
          type="button"
          className="button"
          onClick={() => actions.answerQuestion(question.requestId, { action: "decline" })}
        >
          Skip
        </button>
      </div>
    </div>
  );
}
