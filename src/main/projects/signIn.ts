import { execFile } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { promisify } from "node:util";
import { z } from "zod";

const run = promisify(execFile);

const CredentialsSchema = z.object({
  claudeAiOauth: z.object({ accessToken: z.string().min(1), expiresAt: z.number().optional() }),
});
const AccountSchema = z.object({
  oauthAccount: z.object({ organizationUuid: z.string().min(1) }),
});

export type ClaudeSignIn = { accessToken: string; organizationId: string };

export class ProjectsSignInError extends Error {}

const configDir = () => process.env.CLAUDE_CONFIG_DIR ?? path.join(os.homedir(), ".claude");

async function storedCredentials(): Promise<string | null> {
  if (process.platform === "darwin") {
    const fromKeychain = await run("security", [
      "find-generic-password",
      "-s",
      "Claude Code-credentials",
      "-w",
    ]).then(
      (found) => found.stdout,
      () => null,
    );
    if (fromKeychain) return fromKeychain;
  }
  return fs.promises
    .readFile(path.join(configDir(), ".credentials.json"), "utf8")
    .catch(() => null);
}

export function parseSignIn(credentials: string, account: string, now: number): ClaudeSignIn {
  const parse = (text: string) => {
    try {
      return JSON.parse(text);
    } catch {
      return null;
    }
  };
  const oauth = CredentialsSchema.safeParse(parse(credentials));
  if (!oauth.success) {
    throw new ProjectsSignInError(
      "Claude Code is not signed in to claude.ai. Run `claude` and /login, then reopen this.",
    );
  }
  const { accessToken, expiresAt } = oauth.data.claudeAiOauth;
  if (expiresAt !== undefined && expiresAt <= now) {
    throw new ProjectsSignInError(
      "Claude Code's sign-in has expired. Start `claude` once so it renews it, then refresh.",
    );
  }
  const organization = AccountSchema.safeParse(parse(account));
  if (!organization.success) {
    throw new ProjectsSignInError("Claude Code's sign-in names no organization. Run /login again.");
  }
  return { accessToken, organizationId: organization.data.oauthAccount.organizationUuid };
}

export async function readClaudeSignIn(): Promise<ClaudeSignIn> {
  const credentials = await storedCredentials();
  const accountFile = process.env.CLAUDE_CONFIG_DIR
    ? path.join(process.env.CLAUDE_CONFIG_DIR, ".claude.json")
    : path.join(os.homedir(), ".claude.json");
  const account = await fs.promises.readFile(accountFile, "utf8").catch(() => "");
  return parseSignIn(credentials ?? "", account, Date.now());
}
