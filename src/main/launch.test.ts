import { expect, test, vi } from "vitest";
import { npmLaunch } from "./launch";

const codex = { package: "@agentclientprotocol/codex-acp@2.14.0", args: [] };

test("Codex resolves the current CLI instead of the adapter's cached dependency", () => {
  vi.stubEnv("CODEX_PATH", undefined);
  try {
    const launch = npmLaunch("codex-acp", "node", codex);
    expect(launch).toEqual({
      command: "npx",
      args: [
        "--yes",
        "--package",
        "@agentclientprotocol/codex-acp@2.14.0",
        "--package",
        "@openai/codex@latest",
        "--",
        "codex-acp",
      ],
      env: new Map([["CODEX_PATH", "codex"]]),
    });
  } finally {
    vi.unstubAllEnvs();
  }
});

test("Codex keeps an explicit CLI override", () => {
  vi.stubEnv("CODEX_PATH", "/custom/codex");
  try {
    const launch = npmLaunch("codex-acp", "node", codex);
    expect(launch.env.get("CODEX_PATH")).toBe("/custom/codex");
  } finally {
    vi.unstubAllEnvs();
  }
});

test("other npm agents keep their registry command", () => {
  const launch = npmLaunch("opencode", "node", { package: "opencode@1.0.0", args: ["acp"] });
  expect(launch).toEqual({
    command: "npx",
    args: ["--yes", "opencode@1.0.0", "acp"],
    env: new Map(),
  });
});
