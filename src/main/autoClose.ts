import type { StopReason } from "@agentclientprotocol/sdk";

const CLOSE_DELAY_MS = 4000;

export function createAutoClose(options: { busy(): boolean; close(): void }) {
  let over = false;
  let focused = false;
  let userWrote = false;
  let awaitingAnswer = false;
  let timer: NodeJS.Timeout | null = null;

  function finished() {
    return over && !focused && !userWrote && !awaitingAnswer && !options.busy();
  }

  function consider() {
    if (timer) clearTimeout(timer);
    timer = finished() ? setTimeout(() => finished() && options.close(), CLOSE_DELAY_MS) : null;
  }

  return {
    consider,
    historyLoaded() {
      over = true;
    },
    turnStarted() {
      over = false;
      consider();
    },
    turnEnded(stopReason: StopReason | "error") {
      over = stopReason !== "error";
      consider();
    },
    focus(isFocused: boolean) {
      focused = isFocused;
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
