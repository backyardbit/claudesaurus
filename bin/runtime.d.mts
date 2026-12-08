export type RestartRequest = {
  sessionId?: string | null;
  agentId?: string | null;
  root?: string | null;
  version?: string | null;
};

export function runtimeHome(): string;
export function isSemver(value: string): boolean;
export function compareVersions(a: string, b: string): number;
export function isInsideDir(target: string, parent: string): boolean;
export function electronIntact(root: string): boolean;
export function isRuntimeReady(root: string, checkElectron?: (root: string) => boolean): boolean;
export function latestInstalledVersion(
  home: string,
  afterVersion: string,
  checkElectron?: (root: string) => boolean,
): { version: string; root: string } | null;
export function pruneOldVersions(
  home: string,
  version: string,
  now?: number,
  staleMs?: number,
): void;
export function restartArgs(previousArgs: string[], request: RestartRequest): string[];
export function envWithoutResumeToken(env?: NodeJS.ProcessEnv): NodeJS.ProcessEnv;
export function resolveResumeFileArgs(args: string[]): string[];
export function prepareRuntime(appRoot: string, version: string): string;
export const PNPM: string;
