import type { StopReason } from "@agentclientprotocol/sdk";

const CLOSE_DELAY_MS = 4000;
const LOOKING_MS = 60_000;

export function createAutoClose(options: { busy(): boolean; close(): void }) {
  let over = false;
  let lookedAt = Number.NEGATIVE_INFINITY;
  let userWrote = false;
  let awaitingAnswer = false;
  let timer: NodeJS.Timeout | null = null;

  const finished = () => over && !userWrote && !awaitingAnswer && !options.busy();

  function consider() {
    if (timer) clearTimeout(timer);
    timer = null;
    if (!finished()) return;
    timer = setTimeout(
      () => {
        if (!finished()) return;
        if (Date.now() - lookedAt < LOOKING_MS) consider();
        else options.close();
      },
      Math.max(CLOSE_DELAY_MS, lookedAt + LOOKING_MS - Date.now()),
    );
  }

  return {
    consider,
    historyLoaded() {
      over = true;
      lookedAt = Date.now();
      consider();
    },
    turnStarted() {
      over = false;
      consider();
    },
    turnEnded(stopReason: StopReason | "error") {
      over = stopReason !== "error";
      consider();
    },
    looked() {
      lookedAt = Date.now();
      consider();
    },
    focus(isFocused: boolean) {
      if (isFocused) return;
      lookedAt = Number.NEGATIVE_INFINITY;
      consider();
    },
    userWrote: () => {
      userWrote = true;
    },
    asked: () => {
      awaitingAnswer = true;
    },
    answered: () => {
      awaitingAnswer = false;
    },
  };
}

const IDLE_MS = 3 * 24 * 60 * 60 * 1000;

export function createThreadClose(options: { busy(): boolean; close(): void }) {
  let focused = false;
  let merged = false;
  let timer: NodeJS.Timeout | undefined;

  function activity() {
    clearTimeout(timer);
    if (focused) return;
    timer = setTimeout(
      () => {
        if (!options.busy()) options.close();
      },
      merged ? LOOKING_MS : IDLE_MS,
    );
  }

  function reset() {
    merged = false;
    activity();
  }

  return {
    activity,
    reset,
    focus(value: boolean) {
      focused = value;
      activity();
    },
    merged() {
      merged = true;
      activity();
    },
    turnEnded(reason: StopReason | "error") {
      if (reason !== "end_turn") merged = false;
      activity();
    },
    dispose: () => clearTimeout(timer),
  };
}
