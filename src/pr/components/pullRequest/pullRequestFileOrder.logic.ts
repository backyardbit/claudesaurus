import type { FileDiffMetadata } from "@pierre/diffs";
import { resolveFileDiffPath } from "~/lib/diffRendering";

export type DiffFileTier = "source" | "test" | "generated";

const GENERATED_FILES = new Set([
  "pnpm-lock.yaml",
  "yarn.lock",
  "package-lock.json",
  "bun.lockb",
  "Cargo.lock",
  "go.sum",
  "composer.lock",
  "Gemfile.lock",
]);
const GENERATED_DIRS = new Set(["__snapshots__", "__generated__", "dist", "build", "vendor"]);
const TEST_DIRS = new Set(["__tests__", "tests", "test"]);
const MODULE_EXT = /\.(?:[cm]?[jt]s|[jt]sx)$/;
const IMPORT_RE = /(?:\bfrom|\bimport|\brequire\s*\()\s*\(?\s*["']([^"']+)["']/g;

export function diffFileTier(path: string): DiffFileTier {
  const segs = path.split("/");
  const name = segs.at(-1) ?? "";
  const dirs = segs.slice(0, -1);
  if (
    GENERATED_FILES.has(name) ||
    /\.(?:snap|min\.js|min\.css)$|\.generated\./.test(name) ||
    dirs.some((d) => GENERATED_DIRS.has(d))
  )
    return "generated";
  if (/\.(?:test|spec)\./.test(name) || dirs.some((d) => TEST_DIRS.has(d))) return "test";
  return "source";
}

const stripExt = (p: string) => {
  const dot = p.lastIndexOf(".");
  return dot > p.lastIndexOf("/") ? p.slice(0, dot) : p;
};
const baseName = (p: string) => stripExt(p.split("/").at(-1) ?? "");
const testedBase = (p: string) =>
  (p.split("/").at(-1) ?? "").replace(/\.(?:test|spec)\..*$/, "").replace(/\.[^.]+$/, "");

function resolveRel(fromPath: string, spec: string): string {
  const segs = fromPath.split("/").slice(0, -1);
  for (const part of spec.split("/")) {
    if (part === "." || part === "") continue;
    if (part === "..") segs.pop();
    else segs.push(part);
  }
  return segs.join("/");
}

export function orderDiffFiles(
  files: ReadonlyArray<FileDiffMetadata>,
): ReadonlyArray<FileDiffMetadata> {
  const byPath = new Map<string, FileDiffMetadata[]>();
  for (const file of files) {
    const path = resolveFileDiffPath(file);
    byPath.set(path, [...(byPath.get(path) ?? []), file]);
  }
  const paths = [...byPath.keys()];
  const tiers = new Map(paths.map((p) => [p, diffFileTier(p)] as const));
  const sourcePaths = paths.filter((p) => tiers.get(p) === "source");

  const byMod = new Map<string, string>();
  const byBase = new Map<string, string>();
  const ambiguous = new Set<string>();
  for (const path of sourcePaths) {
    byMod.set(stripExt(path), path);
    const base = baseName(path);
    if (byBase.has(base)) ambiguous.add(base);
    byBase.set(base, path);
  }
  for (const base of ambiguous) byBase.delete(base);

  const imports = new Map<string, Set<string>>();
  for (const path of sourcePaths) {
    const deps = new Set<string>();
    const lines = (byPath.get(path) ?? []).flatMap((f) => [...f.additionLines, ...f.deletionLines]);
    for (const line of lines) {
      for (const m of line.matchAll(IMPORT_RE)) {
        const spec = m[1] ?? "";
        const resolved = (spec.startsWith(".") ? resolveRel(path, spec) : spec).replace(
          MODULE_EXT,
          "",
        );
        const target =
          byMod.get(resolved) ?? byMod.get(`${resolved}/index`) ?? byBase.get(baseName(resolved));
        if (target && target !== path) deps.add(target);
      }
    }
    imports.set(path, deps);
  }

  const remaining = new Set(sourcePaths);
  const sortedSource = [...sourcePaths].sort((a, b) => a.localeCompare(b));
  const orderedSource: string[] = [];
  while (remaining.size > 0) {
    const cands = sortedSource.filter((p) => remaining.has(p));
    const next =
      cands.find((p) => [...(imports.get(p) ?? [])].every((d) => !remaining.has(d))) ?? cands[0]!;
    remaining.delete(next);
    orderedSource.push(next);
  }

  const pos = new Map<string, number>();
  orderedSource.forEach((p, i) => {
    const base = baseName(p);
    if (!pos.has(base)) pos.set(base, i);
  });
  const orderedTests = paths
    .filter((p) => tiers.get(p) === "test")
    .sort(
      (a, b) =>
        (pos.get(testedBase(a)) ?? Number.MAX_SAFE_INTEGER) -
          (pos.get(testedBase(b)) ?? Number.MAX_SAFE_INTEGER) || a.localeCompare(b),
    );
  const orderedGen = paths
    .filter((p) => tiers.get(p) === "generated")
    .sort((a, b) => a.localeCompare(b));
  return [...orderedSource, ...orderedTests, ...orderedGen].flatMap((p) => byPath.get(p) ?? []);
}
