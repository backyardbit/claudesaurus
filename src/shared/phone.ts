export type PhoneInput =
  | { text: string }
  | { key: "Enter" | "Backspace" }
  | { x: number; y: number; scroll?: number };
