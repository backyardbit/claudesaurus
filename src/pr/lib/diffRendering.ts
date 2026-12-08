import type { DiffsThemeNames, FileDiffMetadata } from "@pierre/diffs";
import { parsePatchFiles } from "@pierre/diffs";
import { useSyncExternalStore } from "react";

export type DiffThemeName = DiffsThemeNames;

const readScheme = (): "light" | "dark" =>
  document.documentElement.dataset.scheme === "dark" ? "dark" : "light";

function subscribeScheme(listener: () => void) {
  const observer = new MutationObserver(listener);
  observer.observe(document.documentElement, { attributeFilter: ["data-scheme"] });
  return () => observer.disconnect();
}

export function useTheme() {
  const resolvedTheme = useSyncExternalStore(subscribeScheme, readScheme);
  return {
    resolvedTheme,
    syntaxThemeName: (resolvedTheme === "dark" ? "pierre-dark" : "pierre-light") as DiffThemeName,
  };
}

export function fnv1a32(input: string, seed = 0x811c9dc5, mult = 0x01000193): number {
  let hash = seed >>> 0;
  for (let i = 0; i < input.length; i += 1)
    hash = Math.imul(hash ^ input.charCodeAt(i), mult) >>> 0;
  return hash >>> 0;
}

export type RenderablePatch =
  | { kind: "files"; files: FileDiffMetadata[] }
  | { kind: "raw"; text: string; reason: string };

export function getDiffLineStat(files: ReadonlyArray<FileDiffMetadata>) {
  let additions = 0;
  let deletions = 0;
  for (const file of files) {
    for (const hunk of file.hunks) {
      additions += hunk.additionLines;
      deletions += hunk.deletionLines;
    }
  }
  return { additions, deletions };
}

function compactPartialHunkOffsets(file: FileDiffMetadata): FileDiffMetadata {
  if (!file.isPartial) return file;
  let splitLineStart = 0;
  let unifiedLineStart = 0;
  const hunks = file.hunks.map((hunk) => {
    const next = { ...hunk, splitLineStart, unifiedLineStart };
    splitLineStart += hunk.splitLineCount;
    unifiedLineStart += hunk.unifiedLineCount;
    return next;
  });
  return {
    ...file,
    hunks,
    splitLineCount: splitLineStart,
    unifiedLineCount: unifiedLineStart,
    ...(file.cacheKey ? { cacheKey: `${file.cacheKey}:compact-partial` } : {}),
  };
}

const stripPrefix = (p: string | undefined) =>
  p?.startsWith("a/") || p?.startsWith("b/") ? p.slice(2) : p;

export function getRenderablePatch(
  patch: string | undefined,
  cacheScope = "diff-panel",
  options: { compactPartialHunkOffsets?: boolean } = {},
): RenderablePatch | null {
  const normalized = patch?.trim();
  if (!normalized) return null;
  try {
    const cacheKey = `${cacheScope}:${normalized.length}:${fnv1a32(normalized).toString(36)}:${fnv1a32(normalized, 0x9e3779b9, 0x85ebca6b).toString(36)}`;
    const parsed = parsePatchFiles(normalized, cacheKey);
    const gitHeaders = /^diff --git /m.test(normalized);
    const files = parsed
      .flatMap((p) =>
        options.compactPartialHunkOffsets ? p.files.map(compactPartialHunkOffsets) : p.files,
      )
      .map((f) =>
        gitHeaders
          ? f
          : { ...f, name: stripPrefix(f.name) ?? f.name, prevName: stripPrefix(f.prevName) },
      );
    return files.length > 0
      ? { kind: "files", files }
      : { kind: "raw", text: normalized, reason: "Unsupported diff format. Showing raw patch." };
  } catch {
    return { kind: "raw", text: normalized, reason: "Failed to parse patch. Showing raw patch." };
  }
}

export const resolveFileDiffPath = (f: FileDiffMetadata) => f.name ?? f.prevName ?? "";
export const resolveFileDiffPreviousPath = (f: FileDiffMetadata) => f.prevName ?? f.name ?? "";
export const buildFileDiffRenderKey = (f: FileDiffMetadata) =>
  !f.cacheKey
    ? `${f.prevName ?? "none"}:${f.name}`
    : f.cacheKey.endsWith(":hydrated")
      ? f.cacheKey.slice(0, -":hydrated".length)
      : f.cacheKey;
