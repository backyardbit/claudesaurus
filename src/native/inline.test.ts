import { execFileSync } from "node:child_process";
import { test } from "vitest";

function python(code: string) {
  execFileSync("python3", [
    "-I",
    "-c",
    `
import json, os, runpy, sys
from unittest.mock import patch
app = runpy.run_path("scripts/native.py")
boot = app["helpers"]
block = "block:01234567-1234-5678-abcd-0123456789ab"
machine = "deadbeef-1234-5678-abcd-0123456789ab"
token = "ab" * 12
url = f"claudesaurus-rex://open/odyssey/{machine}/{block}/{token}"
${code}
`,
  ]);
}

test("Linux keeps launch arguments and cwd on the original Rex host", () => {
  python(`
with patch.dict(os.environ, REX_BLOCK=block), patch.object(sys, "platform", "linux"), \\
     patch.object(sys, "argv", ["native.py", "--here", "--agent", "codex", "--cwd", "repo with spaces"]), \\
     patch("sys.stdin.isatty", return_value=True), patch("sys.stdout.isatty", return_value=True), \\
     patch("os.execv", side_effect=SystemExit) as launch:
    try:
        app["main"]()
    except SystemExit as error:
        assert error.code is None
    cmd = launch.call_args.args[1]
    assert cmd[3] == "--inline" and len(cmd[4]) == 24
    assert cmd[5:] == ["--agent", "codex", "--folder", os.path.abspath("repo with spaces")]
`);
});

test("Rex links resolve through saved hosts and verify the machine, block and title", () => {
  python(`
host = {"label":"office", "endpoints":["https://odyssey.example.org"]}
details = {"session_id":"session:a","block":{"host_id":machine,"block_id":block}}
with patch("subprocess.check_output") as read, patch("subprocess.run") as call:
    read.side_effect = [json.dumps({"hosts":[{"host":host}]}),json.dumps(details)]
    call.return_value.returncode = 0
    call.return_value.stdout = json.dumps({"title":boot["pane_title"](token)})
    assert app["remote_pane"](url) == ("office","session:a",token)
    assert read.call_args.args[0] == ["rex","-S","office","block","inspect","-s",block,block,"--json"]
    assert call.call_args.args[0][-4:] == ["-b",block,"title","{}"]
    for link in [url.replace(machine,"a"*8+machine[8:]),url.replace(block,block[:-1]+"c"),url.replace(token,"0"*24)]:
        read.side_effect = [json.dumps({"hosts":[{"host":host}]}),json.dumps(details)]
        try:
            app["remote_pane"](link)
        except app["MissingPane"]:
            continue
        raise AssertionError(link)
`);
});

test("a link cannot supply an arbitrary server, path or launch flags", () => {
  python(`
with patch("subprocess.check_output") as read:
    for link in [url+"?cmd=x",url+"/../x",url.replace("odyssey","--help"),url.replace("odyssey","ssh:evil")]:
        try:
            app["remote_pane"](link)
        except ValueError:
            continue
        raise AssertionError(link)
    read.assert_not_called()
    read.return_value = '{"hosts":[]}'
    try:
        app["remote_pane"](url)
    except app["MissingPane"]:
        pass
    else:
        raise AssertionError()
    read.assert_called_once()
`);
});

test("the Linux handoff uses the owning pane without passing the shell resume token to Rex", () => {
  python(`
with patch.dict(os.environ, REX_BLOCK=block, OSC7577_TOKEN="private"), \\
     patch("socket.gethostname",return_value="Odyssey.example.org"), \\
     patch("subprocess.check_output",return_value=json.dumps({"block":{"host_id":machine}})) as inspect, \\
     patch("subprocess.run") as request:
    request.return_value.returncode=0
    boot["request_panel"](token)
    assert inspect.call_args.args[0] == ["rex","block","inspect","-s",block,block,"--json"]
    assert request.call_args.args[0] == ["rex","open",url]
    for invocation in (inspect,request):
        env=invocation.call_args.kwargs["env"]
        assert "OSC7577_TOKEN" not in env and env["REX_BLOCK"]==block
    assert os.environ["OSC7577_TOKEN"] == "private"
`);
});

test("the host reports missing Mac Accessibility in the requesting terminal", () => {
  python(`
import socket
host,client=socket.socketpair()
with host,client:
    client.sendall(b'{"error":"accessibility"}\\n')
    try:
        boot["receive_descriptor"](host)
    except SystemExit as e:
        assert "Accessibility" in str(e)
    else:
        raise AssertionError()
    assert client.recv(32)==b"reload\\n"
`);
});
