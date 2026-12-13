import { tokens } from "./syntax";

export type Request = { id: number; language: string; source: string };
self.onmessage = ({ data: { id, language, source } }: MessageEvent<Request>) => {
  try {
    self.postMessage({ id, ranges: tokens(language, source) });
  } catch {
    self.postMessage({ id, ranges: [] });
  }
};
