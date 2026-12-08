import type { FileDiffMetadata, SelectedLineRange, SelectionSide } from "@pierre/diffs";
import type { PullRequestReviewPosition } from "~/contracts";

export interface ReviewCommentContext {
  readonly id: string;
  readonly text: string;
  readonly diff: string;
  readonly fenceLanguage?: string | undefined;
}

interface DiffReviewLine {
  readonly change: "context" | "add" | "delete";
  readonly oldLineNumber: number | null;
  readonly newLineNumber: number | null;
  readonly content: string;
}

export function formatReviewCommentFence(language: string, contents: string): string {
  const longest = Math.max(0, ...Array.from(contents.matchAll(/`+/g), (m) => m[0].length));
  const fence = "`".repeat(Math.max(3, longest + 1));
  return `${fence}${language}\n${contents.trimEnd()}\n${fence}`;
}

const trimNl = (s: string) => (s.endsWith("\n") ? s.slice(0, -1) : s);

function walkDiffLines(
  fileDiff: FileDiffMetadata,
  visit: (index: number, line: DiffReviewLine) => boolean | void,
) {
  const expanded = !fileDiff.isPartial;
  let index = 0;
  let oldCtx = 1;
  let newCtx = 1;
  const emit = (
    change: DiffReviewLine["change"],
    oldLineNumber: number | null,
    newLineNumber: number | null,
    raw: string,
  ) => visit(index++, { change, oldLineNumber, newLineNumber, content: trimNl(raw) }) === true;
  const emitGap = (oldStart: number, newStart: number, count: number) => {
    for (let i = 0; i < count; i += 1) {
      if (
        emit("context", oldStart + i, newStart + i, fileDiff.additionLines[newStart + i - 1] ?? "")
      )
        return true;
    }
    return false;
  };

  for (const hunk of fileDiff.hunks) {
    if (expanded) {
      const gap = Math.min(
        hunk.deletionStart + (hunk.deletionCount === 0 ? 1 : 0) - oldCtx,
        hunk.additionStart + (hunk.additionCount === 0 ? 1 : 0) - newCtx,
      );
      if (emitGap(oldCtx, newCtx, gap)) return;
    }
    let oldLine = hunk.deletionStart;
    let newLine = hunk.additionStart;
    let delIdx = hunk.deletionLineIndex;
    let addIdx = hunk.additionLineIndex;
    for (const seg of hunk.hunkContent) {
      if (seg.type === "context") {
        for (let i = 0; i < seg.lines; i += 1) {
          if (
            emit(
              "context",
              oldLine++,
              newLine++,
              fileDiff.additionLines[addIdx++] ?? fileDiff.deletionLines[delIdx] ?? "",
            )
          )
            return;
          delIdx += 1;
        }
        continue;
      }
      for (let i = 0; i < seg.deletions; i += 1) {
        if (emit("delete", oldLine++, null, fileDiff.deletionLines[delIdx++] ?? "")) return;
      }
      for (let i = 0; i < seg.additions; i += 1) {
        if (emit("add", null, newLine++, fileDiff.additionLines[addIdx++] ?? "")) return;
      }
    }
    oldCtx = hunk.deletionStart + hunk.deletionCount + (hunk.deletionCount === 0 ? 1 : 0);
    newCtx = hunk.additionStart + hunk.additionCount + (hunk.additionCount === 0 ? 1 : 0);
  }
  if (expanded) {
    emitGap(
      oldCtx,
      newCtx,
      Math.min(
        fileDiff.deletionLines.length - oldCtx + 1,
        fileDiff.additionLines.length - newCtx + 1,
      ),
    );
  }
}

function findLine(fileDiff: FileDiffMetadata, lineNumber: number, side: SelectionSide | undefined) {
  const find = (left: boolean): { index: number; line: DiffReviewLine } | null => {
    let found: { index: number; line: DiffReviewLine } | null = null;
    walkDiffLines(fileDiff, (index, line) => {
      if ((left ? line.oldLineNumber : line.newLineNumber) === lineNumber) {
        found = { index, line };
        return true;
      }
    });
    return found;
  };
  return find(side === "deletions") ?? find(side !== "deletions");
}

export function resolveDiffReviewPosition(
  fileDiff: FileDiffMetadata,
  lineNumber: number,
  side: SelectionSide | undefined,
): PullRequestReviewPosition | null {
  const found = findLine(fileDiff, lineNumber, side);
  if (!found) return null;
  const { change, oldLineNumber, newLineNumber } = found.line;
  if (change === "add")
    return newLineNumber === null ? null : { kind: "added", newLine: newLineNumber };
  if (change === "delete")
    return oldLineNumber === null ? null : { kind: "deleted", oldLine: oldLineNumber };
  return oldLineNumber === null || newLineNumber === null
    ? null
    : {
        kind: "context",
        oldLine: oldLineNumber,
        newLine: newLineNumber,
        side: side === "deletions" ? "left" : "right",
      };
}

export function buildDiffReviewComment(input: {
  id: string;
  fileDiff: FileDiffMetadata;
  range: SelectedLineRange;
  text: string;
}): ReviewCommentContext | null {
  const a = findLine(input.fileDiff, input.range.start, input.range.side);
  const b = findLine(input.fileDiff, input.range.end, input.range.endSide ?? input.range.side);
  if (!a || !b) return null;
  const [start, end] = a.index <= b.index ? [a.index, b.index] : [b.index, a.index];
  const selected: DiffReviewLine[] = [];
  walkDiffLines(input.fileDiff, (index, line) => {
    if (index >= start && index <= end) selected.push(line);
    if (index > end) return true;
  });
  const oldLines = selected.filter((l) => l.oldLineNumber !== null);
  const newLines = selected.filter((l) => l.newLineNumber !== null);
  return {
    id: input.id,
    text: input.text.trim(),
    diff: [
      `@@ -${oldLines[0]?.oldLineNumber ?? 0},${oldLines.length} +${newLines[0]?.newLineNumber ?? 0},${newLines.length} @@`,
      ...selected.map(
        (l) => `${l.change === "add" ? "+" : l.change === "delete" ? "-" : " "}${l.content}`,
      ),
    ].join("\n"),
    fenceLanguage: "diff",
  };
}
