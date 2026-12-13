import { constants } from "node:fs";
import { open } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { z } from "zod";

const request = z.tuple([
  z.string().startsWith("file://"),
  z.number().int().nonnegative(),
  z.string().nullable(),
]);
const chunkSize = 384 * 1024;
const limit = 128 * 1024 * 1024;

export async function readVideo(args: unknown[]) {
  const [url, offset, previous] = request.parse(args);
  const file = fileURLToPath(url);
  const extension = path.extname(file).toLowerCase();
  if (![".mp4", ".mov", ".m4v", ".webm"].includes(extension))
    throw new Error("Unsupported video file");
  const source = await open(file, constants.O_RDONLY | constants.O_NONBLOCK | constants.O_NOFOLLOW);
  try {
    const info = await source.stat();
    if (!info.isFile() || info.size < 12 || offset >= info.size)
      throw new Error("Invalid video file");
    if (info.size > limit) throw new Error("Video exceeds 128 MiB. Export a smaller clip.");
    const key = [info.dev, info.ino, info.size, info.mtimeMs].join("-");
    if (offset > 0 && previous !== key) throw new Error("Video changed during transfer");
    const header = Buffer.alloc(12);
    await source.read(header, 0, 12, 0);
    const webm = extension === ".webm";
    if (
      webm
        ? header.readUInt32BE(0) !== 0x1a45dfa3
        : !["ftyp", "moov", "mdat", "wide", "free"].includes(header.toString("ascii", 4, 8))
    )
      throw new Error("Unrecognized video format");
    const bytes = Buffer.alloc(Math.min(chunkSize, info.size - offset));
    const { bytesRead } = await source.read(bytes, 0, bytes.length, offset);
    if (bytesRead === 0) throw new Error("Incomplete video");
    return {
      key,
      size: info.size,
      type: webm ? "video/webm" : extension === ".mov" ? "video/quicktime" : "video/mp4",
      data: bytes.toString("base64", 0, bytesRead),
    };
  } finally {
    await source.close();
  }
}
