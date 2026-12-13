import type { MainMessage, UiMessage } from "../shared/protocol";
import type { TerminalTheme } from "./theme";

export type ChatOptions = {
  cwd: string;
  history(): readonly MainMessage[];
  onNavigate(): void;
  onDraft(text: string): boolean;
  onQuit(): void;
  onFocus(focused: boolean): void;
};

export type ChatPage = {
  root: {
    setTitle(title: string): void;
    setClipboard(text: string): void;
    stop(restart?: boolean): void;
  };
  theme(): TerminalTheme | null;
  send(message: MainMessage): void;
  observe(message: MainMessage): void;
  onMessage(handle: (message: UiMessage) => void): void;
};
