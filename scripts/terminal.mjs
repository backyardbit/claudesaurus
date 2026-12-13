import { execFileSync } from "node:child_process";
import { createConnection } from "node:net";
import { homedir } from "node:os";
import WebSocket from "ws";

const [, , rex, session_id, block_id] = process.argv;
const target = { session_id, block_id };
const socket = `${homedir()}/Library/Application Support/rex/server.sock`;
const terminal = "rex.data.terminal.v1";
const control = connect("control", "rex.control.v1");
let sequence = 0;
const pending = new Map();

function connect(path, protocol) {
  const ws = new WebSocket(`ws://rex/api/${path}`, protocol, {
    createConnection: () => createConnection(socket),
  });
  ws.on("error", (error) => console.error(error.message));
  ws.on("close", () => {
    console.error("Rex terminal disconnected");
    process.exit();
  });
  return ws;
}

function call(method, payload) {
  const id = String(++sequence);
  return new Promise((resolve, reject) => {
    pending.set(id, { resolve, reject });
    control.send(JSON.stringify({ type: "request", id, method, payload }));
  });
}

control.once("open", () => {
  control.send(
    JSON.stringify({
      type: "hello",
      api_revision: 31,
      api_min_revision: 11,
      client: { kind: "cli", name: "Claudesaurus", version: "1", platform: "macos" },
    }),
  );
});
control.on("message", (data) => {
  const msg = JSON.parse(data.toString());
  if (msg.type === "welcome") return attach();
  const request = pending.get(msg.id);
  if (!request || msg.type !== "response") return;
  pending.delete(msg.id);
  if (msg.error) request.reject(new Error(msg.error.message));
  else request.resolve(msg.payload);
});

function resize() {
  const { columns, rows } = process.stdout;
  return call("com.superlogical.terminal.resize", { ...target, args: { columns, rows } });
}

async function attach() {
  await call("session.attach", { session_id });
  await call("session.own_block", { session_id, block_ids: [block_id], mode: "request" });
  await resize();
  const { ticket } = await call("data.connect", {
    ...target,
    data_ref_id: "terminal",
    subprotocol: terminal,
  });
  const data = connect("data", terminal);
  data.once("open", () =>
    data.send(Buffer.concat([Buffer.from([1]), Buffer.from(ticket, "base64url")])),
  );
  data.once("message", (welcome) => {
    if (welcome[0] !== 0x81) throw new Error("Terminal data connection rejected");
    data.on("message", (chunk) => {
      if (!process.stdout.write(output(chunk))) {
        data.pause();
        process.stdout.once("drain", () => data.resume());
      }
    });
  });
}

let snapshot = Buffer.alloc(0);
let header = true;
function output(chunk) {
  if (!snapshot) return chunk;
  snapshot = Buffer.concat([snapshot, chunk]);
  if (header) {
    if (snapshot.length < 10) return Buffer.alloc(0);
    if (snapshot.toString("ascii", 0, 8) !== "GHOSTSNP" || snapshot.readUInt16LE(8) !== 1)
      throw new Error("Unknown terminal snapshot");
    snapshot = snapshot.subarray(10);
    header = false;
  }
  while (snapshot.length >= 10) {
    const end = 10 + snapshot.readUInt32LE(2);
    if (end > 64 * 1024 * 1024) throw new Error("Snapshot record too large");
    if (snapshot.length < end) break;
    const tag = snapshot.readUInt16LE(0);
    snapshot = snapshot.subarray(end);
    if (tag === 6) {
      snapshot = null;
      const screen = execFileSync(
        rex,
        ["capture", "-s", session_id, "-b", block_id, "--format=vt", "--trim"],
        { encoding: "utf8", maxBuffer: 16777216 },
      );
      process.stdout.on("resize", resize);
      process.stdin.setRawMode(true);
      process.stdin.setEncoding("utf8");
      process.stdin.on("data", (data) =>
        call("com.superlogical.terminal.write", { ...target, args: { data } }),
      );
      return screen.replace(/\n$/, "").replace(/(?<!\r)\n/g, "\r\n");
    }
  }
  return Buffer.alloc(0);
}
