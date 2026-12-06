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

const DefaultSchema = z
  .union([
    z.string().transform((value) => [value]),
    z.number().transform((value) => [String(value)]),
    z.boolean().transform((value) => (value ? [ON] : [])),
    z.array(z.string()),
  ])
  .catch([]);

const PropertySchema = z.object({
  type: z.string(),
  title: z.string().nullish(),
  description: z.string().nullish(),
  enum: z.array(z.string()).nullish(),
  oneOf: z.array(OptionSchema).nullish(),
  items: z
    .object({ enum: z.array(z.string()).nullish(), anyOf: z.array(OptionSchema).nullish() })
    .nullish(),
  default: DefaultSchema,
  _meta: z.object({ codex: z.object({ isSecret: z.boolean().optional() }).optional() }).nullish(),
});

type Property = z.infer<typeof PropertySchema>;

function choices(
  titled: z.infer<typeof OptionSchema>[] | null | undefined,
  plain?: string[] | null,
) {
  if (titled) {
    return titled.map((option) => ({
      value: option.const,
      title: option.title ?? option.const,
      description: option.description ?? null,
      preview: option._meta?.["_claude/askUserQuestionOption"]?.preview ?? null,
    }));
  }
  return (plain ?? []).map((value) => ({ value, title: value, description: null, preview: null }));
}

function field(key: string, property: Property): Field | null {
  const label = {
    key,
    title: property.title ?? null,
    description: property.description ?? null,
    initial: property.default,
  };
  switch (property.type) {
    case "string":
      if (property.oneOf || property.enum) {
        const options = choices(property.oneOf, property.enum);
        return { ...label, kind: "choice", choices: options, multiple: false };
      }
      return { ...label, kind: "text", secret: property._meta?.codex?.isSecret === true };
    case "array": {
      const options = choices(property.items?.anyOf, property.items?.enum);
      return { ...label, kind: "choice", choices: options, multiple: true };
    }
    case "number":
    case "integer":
      return { ...label, kind: "number", integer: property.type === "integer" };
    case "boolean":
      return { ...label, kind: "boolean" };
    default:
      return null;
  }
}

export function formFields(form: QuestionForm): Field[] {
  return Object.entries(form.properties ?? {}).flatMap(([key, raw]) => {
    const property = PropertySchema.safeParse(raw);
    const parsed = property.success ? field(key, property.data) : null;
    return parsed ? [parsed] : [];
  });
}

export function initialValues(fields: Field[]) {
  return Object.fromEntries(fields.map((entry) => [entry.key, entry.initial]));
}

function contentValue(entry: Field, value: string[]): ElicitationContentValue | null {
  const text = value.join("").trim();
  switch (entry.kind) {
    case "boolean":
      return value.length > 0;
    case "choice":
      if (value.length === 0) return null;
      return entry.multiple ? value : (value[0] ?? null);
    case "text":
      return text === "" ? null : text;
    case "number": {
      const number = Number(text);
      if (text === "" || !Number.isFinite(number)) return null;
      return entry.integer ? Math.trunc(number) : number;
    }
    default:
      return null;
  }
}

export function answerContent(fields: Field[], values: Values) {
  return Object.fromEntries(
    fields.flatMap((entry) => {
      const answer = contentValue(entry, values[entry.key] ?? []);
      return answer === null ? [] : [[entry.key, answer]];
    }),
  );
}

export function missingRequired(form: QuestionForm, fields: Field[], values: Values) {
  return fields.some(
    (entry) =>
      form.required?.includes(entry.key) && contentValue(entry, values[entry.key] ?? []) === null,
  );
}

type FieldProps = {
  field: Field;
  value: string[];
  set(value: string[]): void;
};

function ChoiceField({ field: entry, value, set }: FieldProps) {
  if (entry.kind !== "choice") return null;
  const preview = entry.choices.find((choice) => value.includes(choice.value))?.preview ?? null;
  function toggle(choice: string) {
    if (entry.kind !== "choice") return;
    const on = value.includes(choice);
    if (entry.multiple) set(on ? value.filter((item) => item !== choice) : [...value, choice]);
    else set(on ? [] : [choice]);
  }
  const On = entry.multiple ? SquareCheck : CircleDot;
  const Off = entry.multiple ? Square : Circle;
  return (
    <>
      <div className="question-choices">
        {entry.choices.map((choice) => {
          const on = value.includes(choice.value);
          return (
            <button
              type="button"
              key={choice.value}
              className={on ? "question-choice on" : "question-choice"}
              aria-pressed={on}
              onClick={() => toggle(choice.value)}
            >
              {on ? <On size={15} /> : <Off size={15} />}
              <span>
                <span className="question-choice-title">{choice.title}</span>
                {choice.description && <span className="dim">{choice.description}</span>}
              </span>
            </button>
          );
        })}
      </div>
      {preview && (
        <div className="question-preview">
          <Markdown text={preview} />
        </div>
      )}
    </>
  );
}

function FieldView(props: FieldProps & { submit(): void }) {
  const { field: entry, value, set, submit } = props;
  switch (entry.kind) {
    case "choice":
      return <ChoiceField {...props} />;
    case "boolean": {
      const on = value.length > 0;
      return (
        <button
          type="button"
          className={on ? "question-choice on" : "question-choice"}
          aria-pressed={on}
          onClick={() => set(on ? [] : [ON])}
        >
          {on ? <SquareCheck size={15} /> : <Square size={15} />}
          <span className="question-choice-title">{entry.title ?? entry.key}</span>
        </button>
      );
    }
    default:
      return (
        <input
          className="question-input"
          type={entry.kind === "number" ? "number" : entry.secret ? "password" : "text"}
          step={entry.kind === "number" && entry.integer ? 1 : undefined}
          placeholder={entry.description ?? ""}
          value={value[0] ?? ""}
          onChange={(event) => set([event.target.value])}
          onKeyDown={(event) => {
            if (event.key === "Enter" && !event.nativeEvent.isComposing) submit();
          }}
        />
      );
  }
}

type FormRequest = Extract<QuestionRequest, { kind: "form" }>;

type LinkRequest = Extract<QuestionRequest, { kind: "link" }>;

export function Question({ question }: { question: QuestionRequest }) {
  return question.kind === "form" ? (
    <FormQuestion question={question} />
  ) : (
    <LinkQuestion question={question} />
  );
}

function LinkQuestion({ question }: { question: LinkRequest }) {
  const actions = useActions();
  const agentName = useAppState((state) => state.agent?.name ?? "The agent");
  const [opened, setOpened] = useState(false);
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

function FormQuestion({ question }: { question: FormRequest }) {
  const actions = useActions();
  const agentName = useAppState((state) => state.agent?.name ?? "The agent");
  const fields = formFields(question.form);
  const [values, setValues] = useState<Values>(() => initialValues(fields));
  const blocked = missingRequired(question.form, fields, values);

  function submit() {
    if (blocked) return;
    const content = answerContent(fields, values);
    actions.answerQuestion(question.requestId, { action: "accept", content });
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
            set={(value) => setValues((current) => ({ ...current, [entry.key]: value }))}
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
