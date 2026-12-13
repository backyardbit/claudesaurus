import { z } from "zod";
import { rexJson } from "../main/rexPanes";

const session = z.object({
  active_window_id: z.string(),
  windows: z.array(z.object({ window_id: z.string(), focused_block_id: z.string().nullish() })),
});

async function selected(block: string) {
  const state = await rexJson(["session", "inspect", block, "--json"], session);
  return state.windows.some(
    (w) => w.window_id === state.active_window_id && w.focused_block_id === block,
  );
}

export function focusReport(text: string) {
  let focused: boolean | undefined;
  for (let i = 0; i < text.length; i += 3) {
    if (text.startsWith("\x1b[I", i)) focused = true;
    else if (text.startsWith("\x1b[O", i)) focused = false;
    else return undefined;
  }
  return focused;
}

export function splitFocus(block: string | null, isSelected = selected) {
  let revision = 0;
  return async (focused: boolean, activate: () => void) => {
    const current = ++revision;
    if (!block || !focused) return;
    const active = await isSelected(block).catch(() => false);
    if (active && current === revision) activate();
  };
}
