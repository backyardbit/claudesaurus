export type PhoneInput =
  | { text: string }
  | {
      key:
        | "Enter"
        | "Backspace"
        | "Tab"
        | "Escape"
        | "ArrowLeft"
        | "ArrowRight"
        | "ArrowUp"
        | "ArrowDown";
    }
  | { x: number; y: number; scroll?: number };
