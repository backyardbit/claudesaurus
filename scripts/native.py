"""Start a chat in this Rex pane, or launch a separate session from a Mac."""

import argparse
import base64
import contextlib
import gzip
import hashlib
import json
import os
from pathlib import Path
import re
import runpy
import secrets
import select
import shutil
import socket
import subprocess
import sys
import tempfile
from urllib.parse import urlsplit

root = Path(__file__).resolve().parent.parent
dist = root / "dist/native"
connection = runpy.run_path(str(root / "scripts/rex_forward.py"))["connection"]
boot = (root / "native/boot.py").read_text()
helpers = runpy.run_path(str(root / "native/boot.py"))
pane_title = helpers["pane_title"]
manifest = json.loads((root / "package.json").read_text())
runtime_files = json.loads((root / "bin/runtime-files.json").read_text())


def local_modules():
    modules = root / "node_modules"
    if (modules / "@agentclientprotocol/claude-agent-acp/dist/index.js").is_file():
        return modules
    return helpers["installed_modules"]()


def select_installed_version():
    global root, dist, manifest, boot
    if os.environ.get("CLAUDESAURUS_PACKAGED") != "1":
        return
    home = helpers["runtime_home"]()

    def version(p):
        return tuple(map(int, p.name.split(".")))

    current = tuple(map(int, manifest["version"].split(".")))
    candidates = [
        p
        for p in home.glob("*")
        if re.fullmatch(r"(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*)){2}", p.name)
        and version(p) > current
    ]
    for folder in sorted(candidates, key=version, reverse=True):
        if not all(
            (folder / name).is_file()
            for name in (*runtime_files, "dist/native/Claudesaurus")
        ):
            continue
        try:
            info = json.loads((folder / "package.json").read_text())
        except (OSError, ValueError):
            continue
        if not isinstance(info, dict) or info.get("version") != folder.name:
            continue
        root = folder
        dist = folder / "dist/native"
        manifest = info
        boot = (root / "native/boot.py").read_text()
        return


def bundle(theme, check):
    data = {
        name: (dist / name).read_text()
        for name in ("host.cjs", "host-check.cjs", "mcp.cjs", "pr.cjs", "projects.cjs")
    }
    data.update(bootstrap=boot, theme=theme, version=manifest["version"], runtime=None)
    data["autoUpdate"] = (
        not check
        and os.environ.get("CLAUDESAURUS_PACKAGED") == "1"
        and os.environ.get("CLAUDESAURUS_NO_AUTO_UPDATE") != "1"
    )
    data["offscreen"] = os.environ.get("CHAT_OFFSCREEN") == "1"
    if check or os.environ.get("CHAT_DEMO") == "1":
        data["clip"] = base64.b64encode(
            (root / "test/fixtures/blue.mp4").read_bytes()
        ).decode()
        data["fixture"] = (root / "test/fixtures/hello.jsonl").read_text()
    if os.environ.get("CHAT_DEMO") == "1":
        history = [json.loads(line) for line in data["fixture"].splitlines()]
        answer = next(
            item["update"]["content"] for item in history
            if item.get("update", {}).get("sessionUpdate") == "agent_message_chunk"
        )
        answer["text"] += "\n\n".join(
            f"**Scroll sample {i}**  This is a recorded chat. "
            "Try scrolling, opening a Rex split, then typing a message for a simulated reply."
            for i in range(1, 21)
        )
        data["fixture"] = "\n".join(map(json.dumps, history))
    return gzip.compress(json.dumps(data).encode(), mtime=0)


def line(sock):
    sock.settimeout(30)
    with sock.makefile("rb", buffering=0) as f:
        msg = f.readline(256)
    sock.settimeout(None)
    return msg


def handshake(sock, payload, check):
    if payload is not None:
        if line(sock) != b"upload\n":
            raise RuntimeError("The host did not request a bundle.")
        sock.sendall(payload)
    response = line(sock)
    hello = json.loads(response) if response else {}
    if hello.get("kind") == "failed":
        raise RuntimeError(hello["error"])
    if check and hello.get("replay") is not True:
        raise RuntimeError("Refusing to run a replay against a live agent")
    # Hosts started before the title change still use the visible token.
    os.environ["CHAT_TITLE_VERSION"] = str(hello.get("titleVersion", 1))
    os.environ["CHAT_VIEW"] = hello.get("view", "ui")
    os.environ["CHAT_OFFSCREEN"] = "1" if hello.get("offscreen") else "0"
    if hello.get("kind") != "connected":
        raise RuntimeError(
            "Host did not accept the connection. Check that another Mac client isn't attached."
        )


def run_panel(sock, token, theme, check, control=None, state=None):
    env = {**os.environ, "CHAT_THEME": theme, "CHAT_APP_VERSION": manifest["version"]}
    if control:
        env["CHAT_CONTROL"] = str(control.fileno())
    if state:
        env["CHAT_RECOVERY"] = str(state)
        env["CHAT_KEY"] = "claudesaurus-draft:" + token
    return subprocess.Popen(
        [
            str(dist / ("RexWorkspace" if env.get("CHAT_WORKSPACE_SESSION") else "Claudesaurus")),
            *(["--check"] if check else []),
            pane_title(token)
            if os.environ["CHAT_TITLE_VERSION"] == "2"
            else "Claudesaurus · Native " + token[:8],
        ],
        stdin=sock,
        stdout=sock,
        env=env,
        pass_fds=(control.fileno(),) if control else (),
    )


def start(sock, token, theme, check, verify=None):
    try:
        with run_panel(sock, token, theme, check) as panel:
            try:
                code = panel.wait(timeout=35 if check else None)
                if code:
                    raise RuntimeError(f"Native client exited with status {code}")
            finally:
                if panel.poll() is None:
                    panel.terminate()
        if verify:
            verify()
    finally:
        if check:
            with contextlib.suppress(OSError):
                sock.sendall(b'{"kind":"ui","message":{"type":"quit"}}\n')


@contextlib.contextmanager
def rendezvous():
    # Bind before asking Rex to spawn the host, so there is no race at startup.
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="cs-") as temp:
        with socket.socket(socket.AF_UNIX) as listener:
            listener.bind(temp + "/launch.sock")
            listener.listen(1)
            listener.settimeout(15)
            yield listener


def reload_host(sock, payload, check):
    if line(sock) != b"reload\n":
        raise RuntimeError("Expected restart handshake")
    meta = {"size": len(payload), "digest": hashlib.sha256(payload).hexdigest()}
    sock.sendall(json.dumps(meta).encode() + b"\n")
    handshake(sock, payload, check)


def check_split_focus(sock, rex, session, block):
    sibling = json.loads(
        subprocess.check_output(
            [*rex, "split", "-s", session, "-b", block, "--json", "--", "cat"]
        )
    )["block_ids"][0]
    try:
        subprocess.run([*rex, "block", "focus", "-s", session, block], check=True)
        sock.settimeout(4)
        with sock.makefile("rb") as stream:
            for packet in stream:
                if json.loads(packet).get("kind") == "rexFocus":
                    print("PASS: Rex CLI split focus reached the native bridge")
                    return
        raise RuntimeError("Missing Rex split focus request")
    finally:
        sock.settimeout(None)
        subprocess.run([*rex, "block", "close", "-s", session, sibling], check=True)


def request_restart(sock):
    sock.sendall(
        b'{"kind":"ui","message":{"type":"ready"}}\n{"kind":"ui","message":{"type":"restart"}}\n'
    )
    sock.settimeout(12)
    with sock.makefile("rb") as stream:
        for packet in stream:
            if json.loads(packet).get("kind") == "restart":
                return
    raise RuntimeError("The host did not acknowledge the restart")


def offline_check(cmd, listener, payload, token, theme):
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="cs-") as home:
        env = {**os.environ, "HOME": home}
        for key in ("REX_BLOCK", "OSC7577_TOKEN", "CLAUDESAURUS_RESTART_FILE"):
            env.pop(key, None)
        with subprocess.Popen(
            cmd, env=env, stdout=subprocess.PIPE, stdin=subprocess.DEVNULL, cwd=home
        ) as proc:
            try:
                with listener.accept()[0] as peer:
                    handshake(peer, payload, True)
                    if os.environ["CHAT_VIEW"] == "ui":
                        request_restart(peer)
                        with socket.socket(socket.AF_UNIX) as next_peer:
                            next_peer.connect(
                                str(
                                    Path(home)
                                    / ".local/state/claudesaurus"
                                    / ("native-" + token)
                                    / "chat.sock"
                                )
                            )
                            reload_host(next_peer, payload, True)
                            print(
                                "PASS: /restart replaced the host on its original socket"
                            )
                            start(next_peer, token, theme, True)
                    else:
                        start(peer, token, theme, True)
                transcript = proc.communicate(timeout=8)[0]
                transcript = re.sub(rb"\n+\x1b\[\d+A", b"", transcript)
                if proc.returncode or (
                    os.environ.get("CHAT_VIEW") == "ui"
                    and (
                        b"Write hello.txt" not in transcript
                        or b"replayed text" not in transcript
                    )
                ):
                    raise RuntimeError("Missing replay in terminal")
            finally:
                if proc.poll() is None:
                    proc.terminate()
                    proc.wait(timeout=8)


@contextlib.contextmanager
def peer_connection(rex, session, token, listener, local):
    dest = "~/.local/state/claudesaurus/native-" + token + "/chat.sock"
    if listener:
        with listener.accept()[0] as sock:
            listener.close()
            yield sock
    elif local:
        with socket.socket(socket.AF_UNIX) as sock:
            sock.connect(os.path.expanduser(dest))
            yield sock
    else:
        with connection(rex, session, dest) as sock:
            yield sock


def session_blocks(rex, session):
    result = subprocess.run(
        [*rex, "block", "ls", "-s", session, "--json"], capture_output=True, timeout=12
    )
    if result.returncode and b"session not found" in result.stderr.lower():
        return []
    result.check_returncode()
    listing = json.loads(result.stdout)
    return [b["block_id"] for b in listing["blocks"]]


CHAT_TAB = "Claudesaurus"


class MissingPane(RuntimeError):
    pass


def check_session(rex, session, token, block=None):
    # A socket is scoped to the host, but the user's reconnect command names
    # one Rex session. Do not silently attach to a pane in a different session.
    blocks = [block] if block else session_blocks(rex, session)
    for target in blocks:
        result = subprocess.run(
            [*rex, "block", "call", "-s", session, "-b", target, "title", "{}"],
            capture_output=True,
            timeout=12,
        )
        if result.returncode:
            if b"not found" in result.stderr.lower():
                continue
            result.check_returncode()
        if json.loads(result.stdout).get("title") in (
            pane_title(token),
            "Claudesaurus · Native " + token[:8],
        ):
            return
    raise MissingPane("The selected Rex session does not contain this native chat.")


def recover(stack, rex, session, token, local, control, check, reload_bundle=None):
    for delay in (0, 0.5, 1, 2, 4, 8, 12, 15, 20, 30, 30, 30):
        if control and select.select([control], [], [], delay)[0]:
            return None
        if not control and delay:
            select.select([], [], [], delay)
        try:
            check_session(rex, session, token)
            sock = stack.enter_context(
                peer_connection(rex, session, token, None, local)
            )
            if reload_bundle is not None:
                reload_host(sock, reload_bundle, check)
            else:
                handshake(sock, None, check)
            return sock
        except (OSError, RuntimeError, ValueError, subprocess.SubprocessError) as error:
            stack.close()
            if isinstance(error, MissingPane):
                return None
            print("Waiting for the existing Rex chat…", file=sys.stderr)
    raise RuntimeError("Reconnect timed out. Use the private attach command to resume.")


def launch_child(descriptor, rex, payload, check=False):
    token = descriptor["token"]
    block = descriptor["block"]
    host = descriptor["host"] or (rex[-1] if len(rex) > 1 else "local")
    if (
        not re.fullmatch("[0-9a-f]{24}", token)
        or not re.fullmatch("block:[0-9a-f-]+", block)
        or host.startswith("-")
    ):
        raise ValueError("Invalid child launch")
    with tempfile.TemporaryFile() as data:
        data.write(payload)
        data.seek(0)
        return subprocess.Popen(
            [
                sys.executable,
                "-I",
                str(root / "scripts/native.py"),
                host,
                "--child",
                block,
                token,
                *(["--check"] if check else []),
            ],
            stdin=data,
            stdout=subprocess.DEVNULL,
            start_new_session=True,
        )


def check_handoffs(sock, rex, session, payload):
    commands = [
        {"kind": "ui", "message": {"type": "openProject", "projectId": "chan_fixture"}},
        {
            "kind": "pr",
            "operation": "handoff",
            "id": 43,
            "args": [
                {
                    "reference": {
                        "repository": "backyardbit/claudesaurus",
                        "number": 1,
                    },
                    "prompt": None,
                    "checkout": None,
                }
            ],
        },
    ]
    sock.settimeout(15)
    with sock.makefile("rb") as stream:
        for command in commands:
            sock.sendall(json.dumps(command).encode() + b"\n")
            for raw in stream:
                packet = json.loads(raw)
                if (
                    packet.get("error")
                    or packet.get("message", {}).get("type") == "toast"
                ):
                    raise RuntimeError(str(packet))
                if packet["kind"] != "child":
                    continue
                block = packet["block"]
                if block not in session_blocks(rex, session):
                    raise RuntimeError("Child opened outside the expected Rex session")
                try:
                    with launch_child(packet, rex, payload, True) as child:
                        try:
                            if child.wait(timeout=38):
                                raise RuntimeError("Native child did not launch")
                        finally:
                            if child.poll() is None:
                                child.terminate()
                finally:
                    if block in session_blocks(rex, session):
                        subprocess.run(
                            [*rex, "block", "close", "-s", session, block], check=True
                        )
                break
            else:
                raise RuntimeError("Missing child attachment")
    print("PASS: project tab and PR to chat handoff in the same Rex session")


def supervise(
    stack,
    sock,
    rex,
    session,
    token,
    local,
    theme,
    verify=None,
    state=None,
    payload=None,
):
    children = []
    if payload is None:
        payload = bundle(theme, verify is not None)
    checking = verify is not None
    if not checking:
        key = hashlib.sha256(token.encode()).hexdigest()
        state = Path.home() / "Library/Caches/Claudesaurus/Drafts" / key
    attempt = 0
    while True:
        with contextlib.ExitStack() as panel_stack:
            control, child = socket.socketpair()
            panel_stack.enter_context(control)
            panel_stack.enter_context(child)
            if checking:
                control.settimeout(35)
            panel = run_panel(sock, token, theme, checking, child, state)
            child.close()
            try:
                while True:
                    request = control.recv(1)
                    if request == b"C":
                        children = [p for p in children if p.poll() is None]
                        with control.makefile("rb", buffering=0) as stream:
                            descriptor = json.loads(stream.readline(2048))
                        children.append(launch_child(descriptor, rex, payload))
                        continue
                    if request != b"R":
                        break
                    stack.close()
                    sock = recover(stack, rex, session, token, local, control, checking)
                    if sock is None:
                        control.close()
                        break
                    socket.send_fds(control, [b"S"], [sock.fileno()])
                code = panel.wait(timeout=8)
            finally:
                if panel.poll() is None:
                    panel.terminate()
                    panel.wait(timeout=5)
            if checking and not (attempt == 0 and code == 76):
                if code:
                    raise RuntimeError("Recovery replay failed")
                verify()
                sock.sendall(b'{"kind":"ui","message":{"type":"quit"}}\n')
                return
            if not code:
                return
            stack.close()
            if code == 77:
                select_installed_version()
                payload = bundle(theme, False)
                sock = recover(stack, rex, session, token, local, None, False, payload)
                if sock is None:
                    return
                attempt = 0
                continue
            if code != 75:
                attempt += 1
            if attempt > 2:
                raise RuntimeError(
                    "Native client repeatedly exited. Use the attach command to resume."
                )
            sock = recover(stack, rex, session, token, local, None, checking)
            if sock is None:
                return


def launch_flags(args, local):
    flags = []
    if args.view:
        flags.append(args.view)
        if args.target:
            flags.append(args.target)
    for key in ("agent", "model", "effort", "mode", "resume"):
        if getattr(args, key):
            flags.extend(["--" + key, getattr(args, key)])
    if args.latest:
        flags.append("--continue")
    if args.cwd:
        flags.extend(
            [
                "--folder",
                str(Path(args.cwd).expanduser().resolve())
                if local
                else args.cwd.removeprefix("~/"),
            ]
        )
    return flags


def remote_pane(url):
    uuid = r"[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}"
    match = re.fullmatch(
        rf"claudesaurus-rex://open/([a-z0-9][a-z0-9_-]*)/({uuid})/(block:{uuid})/([0-9a-f]{{24}})",
        url,
    )
    if not match:
        raise ValueError("Invalid Rex pane link")
    hostname, machine, block, token = match.groups()
    hosts = json.loads(subprocess.check_output(["rex", "hosts", "--json"], timeout=10))
    for entry in hosts["hosts"]:
        host = entry["host"]
        label = host["label"]
        if label == "local" or label.startswith("-"):
            continue
        names = [
            label,
            *(urlsplit(endpoint).hostname or "" for endpoint in host["endpoints"]),
        ]
        if host.get("host_id") != machine and not any(
            name.lower().split(".")[0] == hostname for name in names
        ):
            continue
        rex = ["rex", "-S", label]
        try:
            info = json.loads(
                subprocess.check_output(
                    [*rex, "block", "inspect", "-s", block, block, "--json"], timeout=8
                )
            )
            if (
                info["block"]["host_id"] != machine
                or info["block"]["block_id"] != block
            ):
                continue
            check_session(rex, info["session_id"], token, block)
            return label, info["session_id"], token
        except (MissingPane, subprocess.SubprocessError):
            continue
    raise MissingPane("No configured Rex host has this pane.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--from-rex", help=argparse.SUPPRESS)
    parser.add_argument("--workspace", action="store_true", help="Use the standalone Mac client")
    parser.add_argument("--offscreen", action="store_true", help="Prototype Kitty graphics chat")
    parser.add_argument("--split-sync", choices=["baseline", "clip", "kitty"])
    parser.add_argument("--demo", action="store_true", help="Use the recorded chat in the prototype")
    parser.add_argument("--here", action="store_true", help="Use the current Rex pane")
    parser.add_argument(
        "host", nargs="?", help="local (default) or a Rex host such as odyssey"
    )
    parser.add_argument(
        "--check",
        action="store_true",
        help="Replay without model calls. Omit the host for an offline check, or use local to test Mac Rex.",
    )
    parser.add_argument(
        "--session",
        help="Add a background Chat tab to this existing native Rex session",
    )
    parser.add_argument(
        "--handoffs",
        action="store_true",
        help="Include project and PR handoffs in a Rex replay",
    )
    parser.add_argument("--child", nargs=2, help=argparse.SUPPRESS)
    parser.add_argument("--view", choices=["pr", "projects"])
    parser.add_argument("--target")
    parser.add_argument("--attach", nargs=2, metavar=("SESSION", "TOKEN"))
    parser.add_argument(
        "--cwd",
        help="Project folder. Relative to the current directory locally, or home on a remote host",
    )
    for name in ("agent", "model", "effort", "mode", "resume"):
        parser.add_argument("--" + name)
    parser.add_argument("--continue", dest="latest", action="store_true")
    args = parser.parse_args()
    os.environ.pop("CHAT_WORKSPACE_SESSION", None)
    if args.workspace and (
        args.host != "local" or args.here or args.attach or args.session or args.view
        or args.check or args.child or args.offscreen
    ):
        parser.error("--workspace needs a new local session")
    args.workspace_test = args.workspace and args.demo and os.environ.get("CHAT_WORKSPACE_TEST") == "1"
    os.environ.pop("CHAT_SPLIT_SYNC", None)
    if args.split_sync:
        if (
            not args.demo or args.offscreen or args.workspace or args.host != "local"
            or args.session or args.attach or args.here or args.check or args.view or args.child
        ):
            parser.error("--split-sync needs a separate local --demo chat")
        os.environ["CHAT_SPLIT_SYNC"] = args.split_sync
    if args.demo and not (args.offscreen or args.workspace or args.split_sync):
        parser.error("--demo requires --offscreen, --workspace or --split-sync")
    if args.offscreen and (args.check or args.view or args.attach):
        parser.error("Offscreen mode needs a new chat")
    os.environ["CHAT_OFFSCREEN"] = "1" if args.offscreen else "0"
    os.environ["CHAT_DEMO"] = "1" if args.demo else "0"

    if args.handoffs and (not args.host or not args.check or args.view):
        parser.error("--handoffs requires HOST --check")
    if args.target and not args.view:
        parser.error("Specify the viewer for this target")
    if args.resume and args.latest:
        parser.error("Choose --resume or --continue")
    if args.session and (args.attach or args.check):
        parser.error(
            "Use a separate session for the replay check or attach to an existing client."
        )
    if args.attach and (
        args.check
        or args.cwd
        or args.agent
        or args.model
        or args.mode
        or args.effort
        or args.resume
        or args.latest
    ):
        parser.error("Attach takes only a host, session and token.")
    if args.host is not None and (not args.host or args.host.startswith("-")):
        parser.error("Invalid host")
    if sys.platform != "darwin":
        if (
            sys.platform != "linux"
            or args.host
            or args.session
            or args.attach
            or args.child
            or args.from_rex
            or args.check
            or args.offscreen
            or not os.getenv("REX_BLOCK")
            or not sys.stdin.isatty()
            or not sys.stdout.isatty()
        ):
            parser.error(
                "Run claudesaurus in a Linux Rex pane, or start claudesaurus HOST on your Mac."
            )
        os.execv(
            sys.executable,
            [
                sys.executable,
                "-I",
                str(root / "native/boot.py"),
                "--inline",
                secrets.token_hex(12),
                *launch_flags(args, True),
            ],
        )
    if args.from_rex:
        if len(sys.argv) != 3 or sys.argv[1] != "--from-rex":
            parser.error("A Rex link takes no additional arguments.")
        args.host, session, token = remote_pane(args.from_rex)
        args.attach = [session, token]
        os.environ["CHAT_INLINE"] = "1"
    if args.host is None and not args.check:
        args.host = "local"
        if (
            not (args.attach or args.session or args.child)
            and os.environ.get("REX_BLOCK")
            and sys.stdin.isatty()
            and sys.stdout.isatty()
        ):
            args.here = True
    if not shutil.which("node"):
        parser.error("Install Node 22 or newer on this Mac.")
    if args.host is not None and not shutil.which("rex"):
        parser.error(
            "Install Rex on this Mac or use --check by itself for an offline replay."
        )
    local = args.host in (None, "local")
    if args.here and (
        not local
        or args.attach
        or args.child
        or args.session
        or args.check
        or not os.environ.get("REX_BLOCK")
    ):
        parser.error("--here needs a local Rex pane")
    if local and not args.here:
        # A launcher running inside another Rex chat can inherit its server.
        os.environ.pop("REX_SERVER", None)
        os.environ.pop("REX_BLOCK", None)
        if not args.attach and args.host:
            cwd = Path(args.cwd or ".").expanduser().resolve()
            if not cwd.is_dir():
                parser.error(f"No such Mac project directory: {cwd}")
            args.cwd = str(cwd)
    theme = subprocess.check_output(
        [
            "node",
            "-p",
            "JSON.stringify(require('./dist/native/theme.cjs').resolveInitialTheme({inRex:true,shouldUseDarkColors:"
            + (
                "true"
                if subprocess.run(
                    ["defaults", "read", "-g", "AppleInterfaceStyle"],
                    capture_output=True,
                ).returncode
                == 0
                else "false"
            )
            + "}))",
        ],
        cwd=root,
        text=True,
    ).strip()
    with (
        rendezvous()
        if local and not args.attach and not args.child
        else contextlib.nullcontext()
    ) as listener:
        run(parser, args, theme, local, listener)


def run(parser, args, theme, local, listener):
    token = secrets.token_hex(12)
    rex = ["rex"] if local else ["rex", "-S", args.host]
    owned = None
    payload = None
    if args.child:
        block, token = args.child
        if not re.fullmatch("block:[0-9a-f-]+", block) or not re.fullmatch(
            "[0-9a-f]{24}", token
        ):
            parser.error("Invalid child pane")
        session = json.loads(
            subprocess.check_output(
                [*rex, "block", "inspect", "-s", block, block, "--json"]
            )
        )["session_id"]
        payload = sys.stdin.buffer.read()
        theme = json.loads(gzip.decompress(payload))["theme"]
    elif args.attach:
        session, token = args.attach
        if len(token) != 24 or not all(ch in "0123456789abcdef" for ch in token):
            parser.error("Invalid token")
        if args.from_rex:
            payload = bundle(theme, False)
        else:
            check_session(rex, session, token)
    else:
        payload = bundle(theme, args.check)
        if local:
            cmd = [
                sys.executable,
                "-I",
                str(root / "native/boot.py"),
                "--local",
                listener.getsockname(),
                shutil.which("node"),
                str(local_modules()),
            ]
        else:
            cmd = ["python3", "-I", "-c", boot]
        cmd.extend(
            [
                token,
                hashlib.sha256(payload).hexdigest(),
                str(len(payload)),
            ]
        )
        if args.handoffs:
            cmd.extend(["--agent", "claude"])
        cmd.extend(launch_flags(args, local))
        if args.host is None:
            return offline_check(cmd, listener, payload, token, theme)
        if not args.check and not args.workspace:
            subprocess.run([str(dist / "Claudesaurus"), "--preflight"], check=True)
        if args.here:
            os.environ["CHAT_INLINE"] = "1"
            session = os.environ["REX_BLOCK"]
            with subprocess.Popen(cmd) as proc:
                try:
                    with contextlib.ExitStack() as stack:
                        sock = stack.enter_context(
                            peer_connection(rex, session, token, listener, True)
                        )
                        handshake(sock, payload, False)
                        supervise(
                            stack,
                            sock,
                            rex,
                            session,
                            token,
                            True,
                            theme,
                            payload=payload,
                        )
                finally:
                    if proc.poll() is None:
                        proc.terminate()
            return
        label = {"pr": "Pull Request", "projects": "Projects"}.get(args.view, CHAT_TAB)
        if args.session:
            session = args.session
            subprocess.check_output([*rex, "session", "inspect", session, "--json"])
            operation = ["window", "new", "-s", session, label, "--focus=false"]
        else:
            operation = [
                "session",
                "new",
                "Native QA" if args.check else CHAT_TAB,
                "--window",
                label,
            ]
        if local:
            operation.extend(["--cwd", args.cwd])
        result = json.loads(
            subprocess.check_output(
                [*rex, *operation, "--json", "--shell=none", "--", *cmd]
            )
        )
        if args.session:
            owned = result["block_ids"][0]
        else:
            session = result["session_id"]
            owned = result["initial_windows"][0]["block_ids"][0]
    if args.workspace:
        os.environ["CHAT_WORKSPACE_SESSION"] = session
        os.environ["CHAT_WORKSPACE_BLOCK"] = owned
        os.environ["CHAT_WORKSPACE_CWD"] = args.cwd
        os.environ["CHAT_WORKSPACE_NODE"] = shutil.which("node")
        os.environ["CHAT_WORKSPACE_REX"] = shutil.which("rex")
        os.environ["CHAT_WORKSPACE_BRIDGE"] = str(root / "scripts/terminal.mjs")
    connected = False
    try:
        if args.workspace:
            print("Rex workspace", session, flush=True)
        elif not args.check and not args.child and not args.from_rex:
            print(
                "Reconnect with claudesaurus",
                args.host,
                "--attach",
                session,
                token,
                flush=True,
            )
        with contextlib.ExitStack() as stack:
            sock = stack.enter_context(
                peer_connection(rex, session, token, listener, local)
            )
            if args.from_rex:
                if subprocess.run([str(dist / "Claudesaurus"), "--preflight"]).returncode:
                    if line(sock) == b"reload\n":
                        sock.sendall(b'{"error":"accessibility"}\n')
                    return
                reload_host(sock, payload, False)
            else:
                handshake(sock, payload, args.check)
            connected = True
            if args.handoffs:
                check_handoffs(sock, rex, session, payload)
            if args.workspace_test:
                return start(sock, token, theme, False)
            if args.check and (args.view or args.child):
                return start(sock, token, theme, True)
            if not args.check:
                return supervise(
                    stack, sock, rex, session, token, local, theme, payload=payload
                )
            if local:
                check_split_focus(sock, rex, session, owned)
            request_restart(sock)

        def capture():
            return subprocess.check_output(
                [*rex, "capture", "-s", session, "-b", owned, "--trim", "--unwrap"]
            ).strip()

        check_session(rex, session, token, owned)
        if capture():
            raise RuntimeError(
                "Chat exposed terminal text before the Mac panel attached"
            )
        with contextlib.ExitStack() as stack:
            sock = stack.enter_context(
                peer_connection(rex, session, token, None, local)
            )
            reload_host(sock, payload, True)
            print(f"PASS: {args.host} /restart reloaded the host in the same pane")

            def verify():
                if b"Thisisreplayedtext" not in b"".join(capture().split()):
                    raise RuntimeError("Missing sample in Rex transcript")
                print(
                    f"PASS: {args.host} Rex covered tab, reconnect and explicit scrollback"
                )

            with tempfile.TemporaryDirectory(prefix="chat-recovery-") as temp:
                supervise(
                    stack,
                    sock,
                    rex,
                    session,
                    token,
                    local,
                    theme,
                    verify,
                    Path(temp) / "draft",
                )
    finally:
        if args.workspace_test and owned:
            subprocess.run([*rex, "kill", session], stderr=subprocess.DEVNULL)
        elif owned and (args.check or not connected):
            remaining = session_blocks(rex, session)
            if not args.session and all(b == owned for b in remaining):
                subprocess.run([*rex, "session", "kill", session], check=True)
            elif owned in remaining:
                subprocess.run(
                    [*rex, "block", "close", "-s", session, owned], check=True
                )


if __name__ == "__main__":
    main()
