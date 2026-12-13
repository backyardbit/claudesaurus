import { appPid } from "./lib/app.mjs";

const block = process.argv[2] ?? process.env.REX_BLOCK;
const pid = appPid(block);
process.kill(pid, "SIGUSR1");
console.log("Requested a native interface reload. Active turns and pending questions defer it.");
