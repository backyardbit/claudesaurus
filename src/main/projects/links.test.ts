import { describe, expect, it } from "vitest";
import { openInTerminalBrowser, opensInTerminalBrowser } from "./links";

describe("where a project link opens", () => {
  it("sends claude.ai pages, such as artifacts, to the terminal browser", () => {
    expect(opensInTerminalBrowser("https://claude.ai/code/artifact/455cfdf0")).toBe(true);
    expect(opensInTerminalBrowser("https://claude.ai/artifact/MAgtWWKVtcRc")).toBe(true);
    expect(opensInTerminalBrowser("https://github.com/owner/repo/pull/4")).toBe(false);
    expect(opensInTerminalBrowser("http://claude.ai/code/artifact/1")).toBe(false);
    expect(opensInTerminalBrowser("https://claude.ai.example.com/x")).toBe(false);
    expect(opensInTerminalBrowser("not a url")).toBe(false);
  });

  it("opens a tab in the browser beside it, or splits a new one when that fails", async () => {
    const asked: string[][] = [];
    await openInTerminalBrowser("https://claude.ai/a", async (args) => {
      asked.push(args);
    });
    expect(asked).toEqual([["new-tab", "https://claude.ai/a"]]);

    const retried: string[][] = [];
    await openInTerminalBrowser("https://claude.ai/a", async (args) => {
      retried.push(args);
      if (args[0] === "new-tab") throw new Error("several browsers are open here");
    });
    expect(retried).toEqual([
      ["new-tab", "https://claude.ai/a"],
      ["open", "https://claude.ai/a", "--split", "right"],
    ]);
  });
});
