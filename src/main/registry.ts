import fs from "node:fs";
import path from "node:path";
import { z } from "zod";
import { cacheHome, ErrorMessageSchema, writeAtomic } from "./util";

const REGISTRY_URL = "https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json";
const FETCH_TIMEOUT_MS = 8000;

export const CLAUDE_ID = "claude-acp";

const SUPPORTED = [
  [CLAUDE_ID, "claude", "Claude"],
  ["codex-acp", "codex", "Codex"],
  ["grok-build", "grok", "Grok"],
  ["cursor", "cursor", "Cursor"],
  ["antigravity-acp", "antigravity", "Antigravity"],
  ["opencode", "opencode", "OpenCode"],
  ["kiro", "kiro", "Kiro"],
  ["muse-code", "muse", "Muse Code"],
  ["pi-acp", "pi", "Pi"],
] as const;

export const SUPPORTED_IDS: readonly string[] = SUPPORTED.map(([id]) => id);
const KNOWN_IDS = new Map(
  SUPPORTED.flatMap(([id, alias]): [string, string][] => [
    [alias, id],
    [id, id],
  ]),
);
const NAMES = new Map<string, string>(SUPPORTED.map(([id, , name]) => [id, name]));

export const SUPPORTED_ALIASES = SUPPORTED.map(([, alias]) => alias);
export const isSupported = (agentId: string) => SUPPORTED_IDS.includes(agentId);
export const unsupportedAgent = (agentId: string) =>
  `Claudesaurus does not run ${agentId}. Use one of ${SUPPORTED_ALIASES.join(", ")}.`;
export const agentName = (agentId: string, entry: RegistryAgent | null) =>
  NAMES.get(agentId) ?? entry?.name ?? agentId;

const BinaryTargetSchema = z.object({
  archive: z.string(),
  cmd: z.string(),
  args: z.array(z.string()).optional(),
  env: z.record(z.string(), z.string()).optional(),
  sha256: z.string().optional(),
});
export type BinaryTarget = z.infer<typeof BinaryTargetSchema>;

const PackageSchema = z.object({ package: z.string(), args: z.array(z.string()).optional() });
const PathSegmentSchema = z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$/);
export const RegistryAgentSchema = z.object({
  id: PathSegmentSchema,
  name: z.string(),
  version: PathSegmentSchema,
  description: z.string().optional(),
  distribution: z.object({
    binary: z.record(z.string(), BinaryTargetSchema).optional(),
    npx: PackageSchema.optional(),
    uvx: PackageSchema.optional(),
  }),
});
export type RegistryAgent = z.infer<typeof RegistryAgentSchema>;

export type Distribution =
  | { kind: "binary"; target: BinaryTarget }
  | { kind: "npx" | "uvx"; package: string; args: string[] };

export function parseRegistry(json: string): RegistryAgent[] {
  try {
    const parsed = z.object({ agents: z.array(z.unknown()) }).safeParse(JSON.parse(json));
    if (!parsed.success) return [];
    const seen = new Set<string>();
    return parsed.data.agents.flatMap((entry) => {
      const agent = RegistryAgentSchema.safeParse(entry);
      if (!agent.success || seen.has(agent.data.id)) return [];
      seen.add(agent.data.id);
      return [agent.data];
    });
  } catch {
    return [];
  }
}

const SYSTEMS = new Map([
  ["darwin", "darwin"],
  ["linux", "linux"],
  ["win32", "windows"],
]);
const CPUS = new Map([
  ["arm64", "aarch64"],
  ["x64", "x86_64"],
]);

export function platformTarget(platform: string, arch: string, musl: boolean) {
  const system = SYSTEMS.get(platform);
  const cpu = CPUS.get(arch);
  return system && cpu ? `${system}-${cpu}${system === "linux" && musl ? "-musl" : ""}` : null;
}

export function currentTarget() {
  const report = process.platform === "linux" ? process.report?.getReport() : null;
  const header = z
    .object({ header: z.object({ glibcVersionRuntime: z.string().optional() }) })
    .safeParse(report);
  return platformTarget(
    process.platform,
    process.arch,
    header.success && !header.data.header.glibcVersionRuntime,
  );
}

export function pickDistribution(agent: RegistryAgent, target: string | null): Distribution | null {
  const { binary, npx, uvx } = agent.distribution;
  const build = target ? binary?.[target] : undefined;
  if (build) return { kind: "binary", target: build };
  if (npx) return { kind: "npx", package: npx.package, args: npx.args ?? [] };
  if (uvx) return { kind: "uvx", package: uvx.package, args: uvx.args ?? [] };
  return null;
}

export function resolveAgentId(name: string) {
  const trimmed = name.trim();
  return KNOWN_IDS.get(trimmed.toLowerCase()) ?? trimmed;
}

export function pickerOrder(agents: RegistryAgent[], target: string | null) {
  return SUPPORTED_IDS.flatMap((id) => {
    const agent = agents.find((c) => c.id === id);
    return agent && pickDistribution(agent, target) ? [agent] : [];
  });
}

export async function loadRegistry(home = cacheHome(), allowCached = true) {
  const file = path.join(home, "registry.json");
  try {
    const response = await fetch(REGISTRY_URL, { signal: AbortSignal.timeout(FETCH_TIMEOUT_MS) });
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    const text = await response.text();
    const agents = parseRegistry(text);
    if (agents.length === 0) throw new Error("the index lists no agents");
    writeAtomic(file, text);
    return agents;
  } catch (error) {
    if (!allowCached) throw error;
    try {
      const cached = parseRegistry(fs.readFileSync(file, "utf8"));
      if (cached.length > 0) return cached;
    } catch {}
    throw new Error(
      `Could not fetch the ACP registry (${ErrorMessageSchema.parse(error)}), and none is cached.`,
    );
  }
}
