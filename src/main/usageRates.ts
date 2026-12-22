export const rates = new Map<
  string,
  readonly [input: number, output: number, cacheRead: number, cacheWrite: number]
>();
for (const model of [
  "gpt-4o-transcribe-diarize",
  "gpt-4o-audio-preview-2024-12-17",
  "gpt-4o-audio-preview-2025-06-03",
  "gpt-4o-transcribe",
])
  rates.set(model, [2.5, 10, 2.5, 2.5]);
for (const model of ["claude-haiku-4-5-20251001", "claude-haiku-4-5"])
  rates.set(model, [1, 5, 0.1, 1.25]);
for (const model of [
  "claude-sonnet-4-5",
  "claude-sonnet-4-5-20250929",
  "claude-sonnet-4-6",
  "claude-sonnet-4-5-20250929-v1:0",
])
  rates.set(model, [3, 15, 0.3, 3.75]);
for (const model of ["claude-sonnet-5"]) rates.set(model, [2, 10, 0.2, 2.5]);
for (const model of ["claude-sonnet-5-5"]) rates.set(model, [2, 10, 0.1, 2.5]);
for (const model of [
  "claude-opus-4-5-20251101",
  "claude-opus-4-5",
  "claude-opus-4-6",
  "claude-opus-4-6-20260205",
  "claude-opus-4-7",
  "claude-opus-4-7-20260416",
  "claude-opus-5",
  "claude-opus-4-8",
])
  rates.set(model, [5, 25, 0.5, 6.25]);
for (const model of ["claude-fable-5", "claude-mythos-5", "claude-mythos-preview"])
  rates.set(model, [10, 50, 1, 12.5]);
for (const model of ["claude-fable-5-1", "claude-mythos-5-1"])
  rates.set(model, [10, 50, 0.25, 12.5]);
for (const model of ["claude-opus-5-5", "claude-opus-5-6"]) rates.set(model, [4, 20, 0.2, 5]);
for (const model of ["gpt-4", "gpt-4-0613"]) rates.set(model, [30, 60, 30, 30]);
for (const model of ["gpt-4-1106-preview", "gpt-4-turbo", "gpt-4-turbo-2024-04-09"])
  rates.set(model, [10, 30, 10, 10]);
for (const model of [
  "gpt-4.1",
  "gpt-4.1-2025-04-14",
  "o3",
  "o3-2025-04-16",
  "o4-mini-deep-research",
  "o4-mini-deep-research-2025-06-26",
])
  rates.set(model, [2, 8, 0.5, 2]);
for (const model of ["gpt-4.1-mini", "gpt-4.1-mini-2025-04-14"])
  rates.set(model, [0.4, 1.6, 0.1, 0.4]);
for (const model of ["gpt-4.1-nano", "gpt-4.1-nano-2025-04-14"])
  rates.set(model, [0.1, 0.4, 0.025, 0.1]);
for (const model of [
  "gpt-4o",
  "gpt-4o-2024-08-06",
  "gpt-4o-2024-11-20",
  "gpt-4o-search-preview",
  "gpt-4o-search-preview-2025-03-11",
])
  rates.set(model, [2.5, 10, 1.25, 2.5]);
for (const model of ["gpt-4o-2024-05-13"]) rates.set(model, [5, 15, 5, 5]);
for (const model of [
  "gpt-4o-mini",
  "gpt-4o-mini-2024-07-18",
  "gpt-4o-mini-search-preview",
  "gpt-4o-mini-search-preview-2025-03-11",
])
  rates.set(model, [0.15, 0.6, 0.075, 0.15]);
for (const model of ["gpt-4o-mini-audio-preview-2024-12-17"])
  rates.set(model, [0.15, 0.6, 0.15, 0.15]);
for (const model of ["gpt-4o-mini-realtime-preview-2024-12-17"])
  rates.set(model, [0.6, 2.4, 0.3, 0.6]);
for (const model of [
  "gpt-4o-mini-transcribe",
  "gpt-4o-mini-transcribe-2025-03-20",
  "gpt-4o-mini-transcribe-2025-12-15",
])
  rates.set(model, [1.25, 5, 1.25, 1.25]);
for (const model of ["gpt-4o-mini-tts", "gpt-4o-mini-tts-2025-03-20", "gpt-4o-mini-tts-2025-12-15"])
  rates.set(model, [0.6, 10, 0.6, 0.6]);
for (const model of [
  "gpt-5",
  "gpt-5-codex",
  "gpt-5.1",
  "gpt-5.1-codex-max",
  "gpt-5.1-codex",
  "gpt-5.1-chat-latest",
  "gpt-5.1-2025-11-13",
  "gpt-5-2025-08-07",
  "gpt-5-chat",
  "gpt-5-chat-latest",
  "gpt-5-search-api",
  "gpt-5-search-api-2025-10-14",
])
  rates.set(model, [1.25, 10, 0.125, 1.25]);
for (const model of ["gpt-5.1-codex-mini", "gpt-5-mini", "gpt-5-mini-2025-08-07"])
  rates.set(model, [0.25, 2, 0.025, 0.25]);
for (const model of [
  "gpt-5.2",
  "gpt-5.2-codex",
  "gpt-5.2-chat-latest",
  "gpt-5.2-2025-12-11",
  "gpt-5.3-codex",
  "gpt-5.3-chat-latest",
])
  rates.set(model, [1.75, 14, 0.175, 1.75]);
for (const model of ["gpt-5.2-pro", "gpt-5.2-pro-2025-12-11"]) rates.set(model, [21, 168, 21, 21]);
for (const model of ["gpt-5.6", "gpt-5.6-sol"]) rates.set(model, [5, 30, 0.5, 6.25]);
for (const model of ["gpt-5.6-terra"]) rates.set(model, [2, 12, 0.2, 2.5]);
for (const model of ["gpt-5.6-luna"]) rates.set(model, [0.2, 1.2, 0.02, 0.25]);
for (const model of ["gpt-5.6-cyber"]) rates.set(model, [12.5, 75, 1.25, 15.625]);
for (const model of ["gpt-5.5", "gpt-5.5-2026-04-23"]) rates.set(model, [5, 30, 0.5, 5]);
for (const model of [
  "gpt-5.5-pro",
  "gpt-5.5-pro-2026-04-23",
  "gpt-5.4-pro",
  "gpt-5.4-pro-2026-03-05",
])
  rates.set(model, [30, 180, 30, 30]);
for (const model of ["gpt-5.4", "gpt-5.4-2026-03-05"]) rates.set(model, [2.5, 15, 0.25, 2.5]);
for (const model of ["gpt-5.4-mini", "gpt-5.4-mini-2026-03-17"])
  rates.set(model, [0.75, 4.5, 0.075, 0.75]);
for (const model of ["gpt-5.4-nano", "gpt-5.4-nano-2026-03-17"])
  rates.set(model, [0.2, 1.25, 0.02, 0.2]);
for (const model of ["gpt-5-pro", "gpt-5-pro-2025-10-06"]) rates.set(model, [15, 120, 15, 15]);
for (const model of ["gpt-5-nano", "gpt-5-nano-2025-08-07"])
  rates.set(model, [0.05, 0.4, 0.005, 0.05]);
for (const model of ["o1", "o1-2024-12-17"]) rates.set(model, [15, 60, 7.5, 15]);
for (const model of ["o1-pro", "o1-pro-2025-03-19"]) rates.set(model, [150, 600, 150, 150]);
for (const model of ["o3-deep-research", "o3-deep-research-2025-06-26"])
  rates.set(model, [10, 40, 2.5, 10]);
for (const model of ["o3-mini", "o3-mini-2025-01-31"]) rates.set(model, [1.1, 4.4, 0.55, 1.1]);
for (const model of ["o3-pro", "o3-pro-2025-06-10"]) rates.set(model, [20, 80, 20, 20]);
for (const model of ["o4-mini", "o4-mini-2025-04-16"]) rates.set(model, [1.1, 4.4, 0.275, 1.1]);
for (const model of ["claude-mythos-5-2", "claude-fable-5-2"]) rates.set(model, [8, 40, 0.2, 10]);
for (const model of ["gpt-5.5-cyber", "gpt-5.5-cyber-preview"])
  rates.set(model, [12.5, 75, 1.25, 12.5]);
for (const model of ["claude-haiku-5-5"]) rates.set(model, [0.1, 0.5, 0.01, 0.125]);
rates.set("gpt-6-astra", [10, 50, 1, 10]);
rates.set("gpt-6-sol", [2, 10, 0.2, 2]);
rates.set("gpt-6-luna", [0.1, 0.5, 0.01, 0.1]);
rates.set("gpt-6.1-sol", [2, 10, 0.1, 2]);
rates.set("gpt-6.1-terra", [1, 5, 0.05, 1]);
rates.set("gpt-6-rosalind", [10, 50, 1, 10]);
rates.set("gpt-6-cyber", [20, 100, 2, 20]);
rates.set("gpt-6-astra-law", [10, 50, 1, 10]);
rates.set("gpt-6.3-astra", [8, 40, 0.4, 8]);
rates.set("gpt-6.2-astra", [8, 40, 0.4, 8]);
rates.set("gpt-6.2-sol", [2, 10, 0.1, 2]);
rates.set("gpt-6.2-astra-law", [8, 40, 0.4, 8]);
rates.set("gpt-6.2-astra-healthcare", [8, 40, 0.4, 8]);
rates.set("gpt-6.2-sol-healthcare", [2, 10, 0.1, 2]);
rates.set("gpt-6-astra-healthcare", [10, 50, 1, 10]);
rates.set("gpt-6.1-sol-healthcare", [2, 10, 0.1, 2]);
rates.set("gpt-6-luna-healthcare", [0.1, 0.5, 0.01, 0.1]);
rates.set("gpt-6.1-terra-healthcare", [1, 5, 0.05, 1]);
rates.set("gpt-6.3-astra-healthcare", [8, 40, 0.4, 8]);
rates.set("grok-4", [3, 15, 0.75, 3]);
rates.set("grok-4-0709", [3, 15, 0.75, 3]);
rates.set("grok-4-fast-reasoning", [0.2, 0.5, 0.05, 0.2]);
rates.set("grok-4-fast-non-reasoning", [0.2, 0.5, 0.05, 0.2]);
rates.set("grok-code-fast-1", [0.2, 1.5, 0.02, 0.2]);
rates.set("grok-3", [3, 15, 0.75, 3]);
rates.set("grok-3-mini", [0.3, 0.5, 0.075, 0.3]);
