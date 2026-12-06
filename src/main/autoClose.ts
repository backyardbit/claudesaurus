import type { StopReason } from "@agentclientprotocol/sdk";

const CLOSE_DELAY_MS = 4000;

const LOOKING_MS = 60_000;

export function createAutoClose(options: { busy(): boolean; close(): void }) {
  let over = false;
  let lookedAt = Number.NEGATIVE_INFINITY;
  let userWrote = false;
  let awaitingAnswer = false;
  let timer: NodeJS.Timeout | null = null;

  function finished() {
    return over && !userWrote && !awaitingAnswer && !options.busy();
  }

  function consider() {
    if (timer) clearTimeout(timer);
    timer = null;
    if (!finished()) return;
    const looking = lookedAt + LOOKING_MS - Date.now();
    timer = setTimeout(
      () => {
        if (!finished()) return;
        if (Date.now() - lookedAt < LOOKING_MS) consider();
        else options.close();
      },
      Math.max(CLOSE_DELAY_MS, looking),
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
    userWrote() {
      userWrote = true;
    },
    asked() {
      awaitingAnswer = true;
    },
    answered() {
      awaitingAnswer = false;
    },
  };
}
