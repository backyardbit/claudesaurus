import { basename } from "./format";

function pathOf(src: string) {
  const clean = src.replace(/[?#].*$/, "");
  try {
    return decodeURIComponent(clean);
  } catch {
    return clean;
  }
}

const fileUrl = (path: string) => `file://${path.split("/").map(encodeURIComponent).join("/")}`;

export const isVideo = (src: string) => /\.(mp4|m4v|mov|webm)$/i.test(pathOf(src));
export const videoName = (src: string) => basename(pathOf(src));

export function videoUrl(src: string, cwd: string | null) {
  if (/^(https?|file):\/\//i.test(src)) return src;
  const path = pathOf(src);
  if (path.startsWith("/")) return fileUrl(path);
  if (cwd === null || path.startsWith("~") || /^[a-z][a-z\d+.-]*:/i.test(path)) return null;
  return fileUrl(`${cwd.replace(/\/$/, "")}/${path.replace(/^\.\//, "")}`);
}
