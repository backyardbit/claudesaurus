import { mkdtemp, rm, symlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { expect, test } from "vitest";
import { readVideo } from "./media";

test("Video chunks keep boundaries, reject substitutions and never follow a file symlink", async () => {
  const folder = await mkdtemp(path.join(tmpdir(), "media-"));
  try {
    const file = path.join(folder, "clip #2.mp4");
    const url = pathToFileURL(file).href;
    const contents = Buffer.alloc(512000, 8);
    contents.write("ftyp", 4);
    await writeFile(file, contents);
    const first = await readVideo([url, 0, null]);
    const begin = Buffer.from(first.data, "base64");
    const next = await readVideo([url, begin.length, first.key]);
    expect(Buffer.concat([begin, Buffer.from(next.data, "base64")]).equals(contents)).toBe(true);
    await expect(readVideo([url, 1, "wrong"])).rejects.toThrow("changed");
    await symlink(file, `${file}.mov`);
    await expect(readVideo([`${url}.mov`, 0, null])).rejects.toThrow();
    await writeFile(file, Buffer.alloc(512));
    await expect(readVideo([url, 0, null])).rejects.toThrow("format");
  } finally {
    await rm(folder, { recursive: true, force: true });
  }
});
