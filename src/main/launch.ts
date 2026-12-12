import { spawn } from "node:child_process";
import type { AgentChoice } from "../shared/protocol";
import type { LaunchCommand } from "./agent";
import { commandPath, installBinary } from "./install";
import {
  agentName,
  CLAUDE_ID,
  currentTarget,
  isSupported,
  loadRegistry,
  pickDistribution,
  pickerOrder,
  type RegistryAgent,
  unsupportedAgent,
} from "./registry";
import { besideNode, cacheHome } from "./util";

export async function prepareLaunch(
  agentId: string,
  claude: { nodePath: string; adapterEntry: string },
  report: (detail: string) => void,
): Promise<{ name: string; launch: LaunchCommand }> {
  if (agentId === CLAUDE_ID) {
    return {
      name: agentName(agentId, null),
      launch: { command: claude.nodePath, args: [claude.adapterEntry], env: new Map() },
    };
  }
  if (!isSupported(agentId)) throw new Error(unsupportedAgent(agentId));
  report("Reading the ACP registry…");
  const entry = (await loadRegistry()).find((c) => c.id === agentId);
  if (!entry) throw new Error(`The ACP registry no longer lists ${agentName(agentId, null)}.`);
  const name = agentName(agentId, entry);
  const distribution = pickDistribution(entry, currentTarget());
  if (!distribution) throw new Error(`${name} publishes no build for this computer.`);
  if (distribution.kind === "binary") {
    const { target } = distribution;
    const folder = await installBinary(cacheHome(), { ...entry, name }, target, report);
    return {
      name,
      launch: {
        command: commandPath(folder, target.cmd),
        args: target.args ?? [],
        env: new Map(Object.entries(target.env ?? {})),
      },
    };
  }
  report(`Starting ${name}, which ${distribution.kind} may first download…`);
  return {
    name,
    launch:
      distribution.kind === "npx"
        ? npmLaunch(agentId, claude.nodePath, distribution)
        : { command: "uvx", args: [distribution.package, ...distribution.args], env: new Map() },
  };
}

export function npmLaunch(
  agentId: string,
  nodePath: string,
  distribution: { package: string; args: string[] },
): LaunchCommand {
  const codex = agentId === "codex-acp";
  return {
    command: besideNode(nodePath, "npx"),
    args: codex
      ? [
          "--yes",
          "--package",
          distribution.package,
          "--package",
          "@openai/codex@latest",
          "--",
          "codex-acp",
          ...distribution.args,
        ]
      : ["--yes", distribution.package, ...distribution.args],
    env: codex ? new Map([["CODEX_PATH", process.env.CODEX_PATH ?? "codex"]]) : new Map(),
  };
}

export async function agentChoices(claudeVersion: string): Promise<AgentChoice[]> {
  let entries: RegistryAgent[] = [];
  try {
    entries = pickerOrder(await loadRegistry(), currentTarget());
  } catch {}
  return [
    {
      id: CLAUDE_ID,
      name: agentName(CLAUDE_ID, null),
      version: claudeVersion,
      description: "Anthropic's Claude Code, built in",
    },
    ...entries
      .filter((entry) => entry.id !== CLAUDE_ID)
      .map((entry) => ({
        id: entry.id,
        name: agentName(entry.id, entry),
        version: entry.version,
        description: entry.description ?? null,
      })),
  ];
}

export function openRexPane(command: LaunchCommand, cwd: string, label: string) {
  const block = process.env.REX_BLOCK;
  if (!block) return null;
  return new Promise<boolean>((resolve) => {
    const rex = spawn("rex", rexPaneArgs(block, command, cwd, label), { stdio: "ignore" });
    rex.on("error", () => resolve(false));
    rex.on("exit", (code) => resolve(code === 0));
  });
}

export function rexPaneArgs(block: string, command: LaunchCommand, cwd: string, label: string) {
  return [
    "split",
    "-b",
    block,
    "--split=below",
    "--ratio=40",
    `--label=${label}`,
    `--cwd=${cwd}`,
    "--wait",
    "--",
    "env",
    ...[...command.env].map(([key, value]) => `${key}=${value}`),
    command.command,
    ...command.args,
  ];
}
