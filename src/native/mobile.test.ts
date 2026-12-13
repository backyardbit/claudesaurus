import { expect, test } from "vitest";
import type { PhoneInput } from "../shared/phone";
import { kittyFrame, phoneKeys, phoneOwner } from "./mobile";

test("only the connected phone sizing this pane activates the renderer", () => {
  const devices = {
    clients: [
      { client_id: "desktop", info: { platform: "macos" } },
      { client_id: "tablet", info: { platform: "iPadOS" } },
      { client_id: "phone", info: { platform: "ios" } },
      { client_id: "old", info: { platform: "iOS" }, connection_state: "disconnected" },
      { client_id: "cli" },
    ],
  };
  for (const id of ["desktop", "old", "cli", null]) expect(phoneOwner(id, devices)).toBe(false);
  for (const id of ["tablet", "phone"]) expect(phoneOwner(id, devices)).toBe(true);
});

test("Kitty transmits one image with a stable id and placement in bounded chunks", () => {
  const data = Buffer.alloc(9001, 82).toString("base64");
  const frame = kittyFrame(data, 42, 35);
  const chunks = frame.slice(3).split("\x1b\\").slice(0, -1);
  expect(chunks[0]).toContain("a=T,f=100,t=d,q=2,i=4217,p=1,C=1,c=42,r=35,m=1;");
  expect(chunks.at(-1)).toContain("m=0;");
  const payloads = chunks.map((chunk) => chunk.split(";")[1]);
  expect(payloads.every((p) => p && p.length <= 4096)).toBe(true);
  expect(payloads.join("")).toBe(data);
});

test("Rex touch, drag, and wheel events distinguish taps from scrolling", () => {
  const events: PhoneInput[] = [];
  const input = phoneKeys((event) => events.push(event), 40, 20);
  for (const byte of Buffer.from(
    "\x1b[<0;11;6M\x1b[<0;11;6m\x1b[<0;12;10M\x1b[<32;12;8M\x1b[<0;12;8m\x1b[<64;19;3M",
  ))
    input(Buffer.from([byte]));
  expect(events).toEqual([
    { x: 10.5 / 40, y: 5.5 / 20 },
    { x: 11.5 / 40, y: 7.5 / 20, scroll: expect.closeTo(2) },
    { x: 18.5 / 40, y: 2.5 / 20, scroll: -3 },
  ]);
});

test("split keyboard input, bracketed paste and terminal replies cannot cause accidental sends", () => {
  const events: PhoneInput[] = [];
  const input = phoneKeys((event) => events.push(event), 40, 20);
  for (const byte of Buffer.from("🦕\x7f\x1b[200~test\r\npaste\x1b[201~\x1b_Gi=4217;OK\x1b\\\r"))
    input(Buffer.from([byte]));
  expect(events).toEqual([
    { text: "🦕" },
    { key: "Backspace" },
    { text: "test\npaste" },
    { key: "Enter" },
  ]);
});

test("the split snapshot has its own placement and cannot replace a phone frame", () => {
  const frame = kittyFrame("YWJj", 103, 33, 4218);
  expect(frame).toContain("i=4218,p=1,C=1,c=103,r=33,m=0;YWJj");
  expect(frame).not.toContain("i=4217");
});
