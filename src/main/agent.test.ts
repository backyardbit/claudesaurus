import { expect, test } from "vitest";
import { accountLabel, verifyLaunch } from "./agent";

test.each([
  ["ChatGPT Prolite", "ChatGPT Pro 100"],
  ["ChatGPT Pro", "ChatGPT Pro 200"],
  ["ChatGPT Promax", "ChatGPT Pro 500"],
  ["ChatGPT Plus", "ChatGPT Plus"],
  ["ChatGPT Pro 100", "ChatGPT Pro 100"],
  ["ChatGPT Future", "ChatGPT Future"],
  ["OpenAI API key", "OpenAI API key"],
  ["Claude Pro", "Claude Pro"],
])("displays the account label %s as %s", (label, expected) => {
  expect(accountLabel(label)).toBe(expected);
});

test.each(["authenticated", "unknown", "unauthenticated"])(
  "catalog checks %s status after session startup",
  async (state) => {
    const script = `
 let opened=false;
 require("node:readline").createInterface({input:process.stdin}).on("line",line=>{
  const {id,method}=JSON.parse(line);
  if(method==="session/new")opened=true;
  const result=method==="initialize"?{protocolVersion:1,agentCapabilities:{auth:{status:{}}}}:
   method==="auth/status"?{state:opened?process.argv[1]:"unknown"}:
   {sessionId:"s",configOptions:[{id:"model",name:"Model",category:"model",type:"select",currentValue:"one",options:[{name:"One",value:"one"}]}]};
  console.log(JSON.stringify({jsonrpc:"2.0",id,result}));
 });
 `;
    const models = await verifyLaunch(
      { command: process.execPath, args: ["-e", script, state], env: new Map() },
      {},
      process.cwd(),
    );
    expect(models).toHaveLength(state === "authenticated" ? 1 : 0);
  },
);
