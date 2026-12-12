import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { pathToFileURL } from "node:url";

const root = process.cwd();
const here = path.join(root, "go", "internal", "pr", "testdata");
fs.mkdirSync(path.join(root, ".tmp"), { recursive: true });
const scratch = fs.mkdtempSync(path.join(root, ".tmp", "ghcalls-"));
try {
  const esbuild = createRequire(path.join(root, "package.json"))("esbuild");
  const bundle = path.join(scratch, "github.mjs");
  esbuild.buildSync({
    entryPoints: [path.join(root, "src/main/pr/github.ts")],
    bundle: true,
    platform: "node",
    format: "esm",
    outfile: bundle,
    logLevel: "silent",
  });
  const { createGitHub } = await import(pathToFileURL(bundle).href);

  const bin = path.join(scratch, "bin");
  const cwd = path.join(scratch, "work");
  const log = path.join(scratch, "gh.log");
  fs.mkdirSync(bin);
  fs.mkdirSync(cwd);
  fs.writeFileSync(
    path.join(bin, "gh"),
    `#!/bin/sh\nexec "${process.execPath}" "${path.join(here, "fake-gh.mjs")}" "$@"\n`,
    { mode: 0o755 },
  );
  process.env.PATH = `${bin}${path.delimiter}${process.env.PATH}`;
  process.env.GH_LOG = log;
  execFileSync("gh", ["repo", "view"], { stdio: "ignore" });
  fs.rmSync(log);

  const pr = (repository = "owner/repo", number = 7) => ({ repository, number });
  const file = { changeType: "change", oldPath: "src/old.ts", newPath: "src/new.ts" };
  const draft = (position) => ({ path: "a.ts", position, body: "Why <this> & that?" });
  const calls = [
    ["detail", pr()],
    ["detail", pr("owner/merged")],
    ["detail", pr("owner/nocompare")],
    ["detail", pr("owner/ahead")],
    ["detail", pr("owner/nobase")],
    ["detail", pr("owner/noauth")],
    ["detail", pr("bad repo")],
    ["detail", pr("owner/repo", 0)],
    ["detail", pr("owner/repo", 1.5)],
    ["activity", pr()],
    ["activity", pr("owner/endless")],
    ["diff", pr()],
    ["diff", pr("owner/fail")],
    ["diff", pr("owner/bothfail")],
    ["diff", { ...pr(), cursor: "2" }],
    ["diff", { ...pr(), commit: "abcdef1" }],
    ["diff", { ...pr(), commit: "ABCDEF1", cursor: "3" }],
    ["diff", { ...pr(), cursor: "0" }],
    ["diff", { ...pr(), cursor: "12345678" }],
    ["diff", { ...pr(), commit: "xyz" }],
    ["diffFileContents", { ...pr(), ...file }],
    ["diffFileContents", { ...pr(), ...file, commit: "abcdef1", changeType: "new" }],
    ["diffFileContents", { ...pr(), ...file, changeType: "deleted" }],
    [
      "diffFileContents",
      {
        ...pr(),
        ...file,
        changeType: "rename-changed",
        oldPath: "dir with space/a+b.ts",
        newPath: "ünï/#code?&=.ts",
      },
    ],
    ["diffFileContents", { ...pr(), ...file, changeType: "rename-pure", commit: "abcdef1" }],
    ["diffFileContents", { ...pr(), ...file, newPath: "../outside.ts" }],
    ["diffFileContents", { ...pr(), ...file, oldPath: "a//b.ts" }],
    ["diffFileContents", { ...pr(), ...file, commit: "0000000" }],
    ["diffFileContents", { ...pr(), ...file, commit: "0000000", changeType: "new" }],
    ["diffFileContents", { ...pr(), ...file, newPath: "img/binary.png" }],
    ["diffFileContents", { ...pr(), ...file, newPath: "src/bom.ts" }],
    ["runAction", { ...pr(), action: "merge" }],
    ["runAction", { ...pr(), action: "merge", mergeMethod: "squash" }],
    ["runAction", { ...pr(), action: "enable-auto-merge", mergeMethod: "rebase" }],
    ["runAction", { ...pr(), action: "disable-auto-merge", mergeMethod: "squash" }],
    ["runAction", { ...pr(), action: "update-branch" }],
    ["runAction", { ...pr(), action: "update-branch", updateMethod: "rebase" }],
    ["runAction", { ...pr(), action: "update-branch", updateMethod: "merge" }],
    ["runAction", { ...pr(), action: "draft" }],
    ["runAction", { ...pr(), action: "ready" }],
    ["runAction", { ...pr(), action: "close" }],
    ["runAction", { ...pr(), action: "reopen" }],
    ["runAction", { ...pr("owner/protected"), action: "merge" }],
    ["comment", { ...pr(), body: "A comment\nwith <two> lines & more" }],
    ["update", { ...pr(), title: "New title" }],
    ["update", { ...pr(), body: "New body" }],
    ["update", { ...pr(), title: "Both", body: "" }],
    ["update", { ...pr(), body: "refuse me" }],
    ["updateComment", { ...pr(), commentId: "OK_IC_1", kind: "issue-comment", body: "Edited" }],
    ["updateComment", { ...pr(), commentId: "OK_RC_1", kind: "review-comment", body: "Edited" }],
    ["updateComment", { ...pr(), commentId: "IC_other", kind: "issue-comment", body: "Edited" }],
    [
      "submitReview",
      {
        ...pr(),
        verdict: "comment",
        body: "Summary",
        comments: [
          draft({ kind: "added", newLine: 5 }),
          draft({ kind: "deleted", oldLine: 4 }),
          draft({ kind: "context", oldLine: 8, newLine: 9, side: "left" }),
        ],
      },
    ],
    ["submitReview", { ...pr(), verdict: "approve", body: "  ", comments: [] }],
    [
      "submitReview",
      {
        ...pr(),
        verdict: "request-changes",
        body: "Please fix",
        comments: [draft({ kind: "context", oldLine: 8, newLine: 9, side: "right" })],
      },
    ],
    ["replyToThread", { ...pr(), threadId: "T1", body: "A reply" }],
    ["setThreadResolution", { ...pr(), threadId: "T1", resolved: true }],
    ["setThreadResolution", { ...pr(), threadId: "T1", resolved: false }],
    ["setReaction", { ...pr(), content: "rocket", reacted: true }],
    ["setReaction", { ...pr(), subjectId: "OK_IC_1", content: "thumbs-down", reacted: false }],
    ["setReaction", { ...pr(), subjectId: "IC_other", content: "heart", reacted: true }],
    ["reviewerCandidates", pr()],
    [
      "requestReviewers",
      {
        ...pr(),
        reviewers: [
          { id: "bob", kind: "user" },
          { id: "core", kind: "team" },
        ],
        requested: true,
      },
    ],
    ["requestReviewers", { ...pr(), reviewers: [{ id: "bob", kind: "user" }], requested: false }],
  ];

  const inFlightGhToFinish = () => new Promise((resolve) => setTimeout(resolve, 400));
  const github = createGitHub({ cwd });
  const tidy = (value) =>
    JSON.parse(
      JSON.stringify(value === undefined ? null : value).replaceAll(
        JSON.stringify(cwd).slice(1, -1),
        "/work",
      ),
    );
  const cases = [];
  for (const [method, input] of calls) {
    fs.writeFileSync(log, "");
    let result = null;
    let error = null;
    try {
      result = await github[method](input);
    } catch (thrown) {
      error = thrown.message;
      await inFlightGhToFinish();
    }
    const gh = fs
      .readFileSync(log, "utf8")
      .split("\n")
      .filter(Boolean)
      .map((line) => JSON.parse(line));
    cases.push(tidy({ method, input, gh, result, error }));
  }
  process.stdout.write(`${cases.map((c) => JSON.stringify(c)).join("\n")}\n`);
} finally {
  fs.rmSync(scratch, { recursive: true, force: true });
}
