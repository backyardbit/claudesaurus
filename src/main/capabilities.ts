import type { InitializeResponse, SessionConfigOption } from "@agentclientprotocol/sdk";
import { z } from "zod";
import type { AgentFeatures } from "../shared/protocol";

const SteeringMetaSchema = z
  .object({ steering: z.object({ supported: z.boolean() }) })
  .transform(({ steering }) => steering.supported)
  .catch(false);

export function agentFeatures(initialized: InitializeResponse): AgentFeatures {
  const cap = initialized.agentCapabilities ?? {};
  const sessions = cap.sessionCapabilities ?? {};
  return {
    resume: Boolean(cap.loadSession && sessions.list),
    steer: SteeringMetaSchema.parse(initialized._meta),
    systemPrompt: Boolean(sessions.systemPrompt),
    embeddedContext: Boolean(cap.promptCapabilities?.embeddedContext),
  };
}

const STARTUP_CATEGORIES = new Map([
  ["model", "model"],
  ["effort", "thought_level"],
  ["mode", "mode"],
]);

export const selectChoices = (option: SessionConfigOption) =>
  option.type !== "select" ? [] : option.options.flatMap((e) => ("options" in e ? e.options : [e]));

export function pickStartupConfig(
  requested: ReadonlyMap<string, string>,
  options: SessionConfigOption[],
) {
  const applied: { configId: string; value: string }[] = [];
  const skipped: string[] = [];
  for (const [name, value] of requested) {
    const category = STARTUP_CATEGORIES.get(name);
    const option =
      options.find((c) => c.id === name) ?? options.find((c) => c.category === category);
    if (!option) {
      skipped.push(name);
      continue;
    }
    const choices = selectChoices(option);
    const lower = value.toLowerCase();
    const resolved =
      choices.length === 0
        ? value
        : ((
            choices.find((c) => c.value === value) ??
            choices.find((c) => c.value.toLowerCase() === lower) ??
            choices.find((c) => c.name.toLowerCase() === lower)
          )?.value ?? null);
    if (resolved !== null) applied.push({ configId: option.id, value: resolved });
  }
  return { applied, skipped };
}
