import fs from "node:fs";
import type { SessionConfigOption } from "@agentclientprotocol/sdk";
import { z } from "zod";
import type { AgentIdentity, ModelChoice } from "../shared/protocol";
import { selectChoices } from "./capabilities";
import { statePath, writeAtomic } from "./util";

const favoritesFile = statePath(["model-favorites.json"]);
export function readFavorites(file = favoritesFile) {
  try {
    return z.array(z.string()).parse(JSON.parse(fs.readFileSync(file, "utf8")));
  } catch {
    return [];
  }
}
export function favorite(key: string, enabled: boolean, file = favoritesFile) {
  const keys = new Set(readFavorites(file));
  if (enabled) keys.add(key);
  else keys.delete(key);
  writeAtomic(file, JSON.stringify([...keys]));
  return [...keys];
}

export function discoverModels(
  probe: (id: string) => Promise<SessionConfigOption[]>,
  publish: (models: ModelChoice[], loading: boolean) => void,
) {
  let generation = 0;
  let models: ModelChoice[] = [];
  let refreshed = 0;
  let previous = "";
  let remaining = 0;
  return {
    has(id: string, value: string) {
      return models.some((m) => m.agent.id === id && m.value === value);
    },
    list(agents: AgentIdentity[]) {
      const key = JSON.stringify(agents);
      if (key === previous && Date.now() - refreshed < 30000) return publish(models, remaining > 0);
      previous = key;
      const request = ++generation;
      refreshed = Date.now();
      models = [];
      remaining = agents.length;
      publish(models, remaining > 0);
      for (const agent of agents) {
        void probe(agent.id)
          .catch(() => [])
          .then((options) => {
            if (request !== generation) return;
            const option = options.find((o) => o.category === "model" && o.type === "select");
            if (option)
              models = [
                ...models,
                ...selectChoices(option).map((c) => ({
                  agent,
                  name: c.name,
                  value: c.value,
                  description: c.description ?? null,
                })),
              ];
            publish(models, --remaining > 0);
          });
      }
    },
  };
}
