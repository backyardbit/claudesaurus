"""Receive this launch's pinned bundle in a private directory on the Rex host."""

import base64
import gzip
import hashlib
import json
import os
from pathlib import Path
import re
import signal
import socket
import subprocess
import sys
import termios
import tty
from tempfile import TemporaryDirectory


def pane_title(token):
    # Rex exposes the same string to the tab and the Mac accessibility API.
    # Encode the 32-bit pane ID as eight nonprinting Unicode variation selectors.
    return "Claudesaurus" + "".join(chr(0xFE00 + int(c, 16)) for c in token[:8])


def native_runtime(key):
    if len(key) != 16 or not all(ch in "0123456789abcdef" for ch in key):
        raise ValueError("Invalid native runtime")
    return Path.home() / ".local/share/claudesaurus-native" / key


def runtime_home():
    return (
        Path(os.getenv("XDG_DATA_HOME", Path.home() / ".local/share")) / "claudesaurus"
    )


def installed_modules(key=None):
    if key:
        modules = native_runtime(key) / "node_modules"
        if (modules / "@agentclientprotocol/claude-agent-acp/dist/index.js").is_file():
            return modules
    versions = [
        p
        for p in runtime_home().glob("*/node_modules")
        if all(v.isdigit() for v in p.parent.name.split("."))
        and (p / "@agentclientprotocol/claude-agent-acp/dist/index.js").is_file()
    ]
    if not versions:
        raise SystemExit(
            "Run claudesaurus --setup on this host to install the Claude adapter."
        )
    return max(versions, key=lambda p: tuple(map(int, p.parent.name.split("."))))


def bundle_modules(local_modules, package):
    if not local_modules:
        return installed_modules(package.get("runtime"))
    # A local pane survives upgrades, so its original NODE_PATH can be stale.
    modules = Path(local_modules)
    home = runtime_home()
    version = package["version"]
    if modules.parent.parent == home and re.fullmatch(
        r"[0-9]+\.[0-9]+\.[0-9]+", version
    ):
        updated = home / version / "node_modules"
        if (updated / "@agentclientprotocol/claude-agent-acp/dist/index.js").is_file():
            return updated
    if modules.is_dir():
        return modules
    return installed_modules(package.get("runtime"))


def host_environment(package, local_modules):
    env = os.environ.copy()
    modules = bundle_modules(local_modules, package)
    env["NODE_PATH"] = str(modules)
    # The Mac launcher updates its own runtime. Linux loads the uploaded host
    # code against a separately installed adapter, possibly several releases old.
    env.pop("NATIVE_RUNTIME_VERSION", None)
    if (
        sys.platform == "linux"
        and package.get("autoUpdate")
        and env.get("CLAUDESAURUS_NO_AUTO_UPDATE") != "1"
        and modules.parent.parent == runtime_home()
    ):
        env["NATIVE_RUNTIME_VERSION"] = modules.parent.name
    else:
        env["CLAUDESAURUS_NO_AUTO_UPDATE"] = "1"
    return env


def launch(listener, peer, folder, digest, size, flags, local_modules):
    peer.settimeout(30)
    peer.sendall(b"upload\n")
    with peer.makefile("rb", buffering=0) as stream:
        blob = bytearray()
        while len(blob) < size:
            chunk = stream.read(min(65536, size - len(blob)))
            if not chunk:
                raise SystemExit("Incomplete native bundle.")
            blob.extend(chunk)
    if hashlib.sha256(blob).hexdigest() != digest:
        raise SystemExit("Native bundle checksum mismatch.")
    package = json.loads(gzip.decompress(blob))
    for name in ("host.cjs", "host-check.cjs", "mcp.cjs", "pr.cjs", "projects.cjs"):
        (folder / name).write_text(package[name])
    env = host_environment(package, local_modules)
    env.update(
        NATIVE_BOOT=json.dumps(
            ["python3", "-I", "-c", package["bootstrap"], "--child", digest, str(size)]
        ),
        NATIVE_PEER=str(peer.fileno()),
        NATIVE_LISTENER=str(listener.fileno()),
        NATIVE_THEME=package["theme"],
        NATIVE_OFFSCREEN="1" if package.get("offscreen") else "0",
        CLAUDESAURUS_COMMAND='["claudesaurus"]',
        CLAUDESAURUS_VERSION=package["version"],
    )
    if "fixture" in package:
        (folder / "replay").write_text(package["fixture"])
        (folder / "test clip.mp4").write_bytes(base64.b64decode(package["clip"]))
        env["NATIVE_CLIP"] = (folder / "test clip.mp4").as_uri()
        env.update(
            CLAUDESAURUS_REPLAY=str(folder / "replay"),
            XDG_STATE_HOME=str(folder / "state"),
            XDG_CONFIG_HOME=str(folder / "config"),
            XDG_CACHE_HOME=str(folder / "cache"),
        )
    peer.settimeout(None)
    listener.settimeout(None)
    entry = flags.pop(0) if flags and flags[0] in ("pr", "projects") else "host"
    if entry != "host" and "--folder" in flags:
        pos = flags.index("--folder")
        os.chdir(Path.home() / flags[pos + 1])
        del flags[pos : pos + 2]
    if entry == "host":
        env["NATIVE_RESTART_FILE"] = str(folder / "restart.json")
    proc = subprocess.Popen(
        ["node", str(folder / (entry + ".cjs")), *flags],
        env=env,
        pass_fds=(peer.fileno(), listener.fileno()),
    )
    peer.close()
    try:
        return proc.wait()
    finally:
        if proc.poll() is None:
            proc.terminate()
            proc.wait(timeout=8)


def resume_flags(flags, request):
    keep = []
    skip = {"--resume", "--agent", "--draft-file", "--prompt-file"}
    if request["sessionId"]:
        skip.update(("--model", "--mode", "--effort"))
    args = iter(flags)
    for arg in args:
        if arg in skip:
            next(args, None)
        elif arg != "--continue":
            keep.append(arg)
    keep.extend(["--agent", request["agentId"]])
    if request["sessionId"]:
        keep.extend(["--resume", request["sessionId"]])
    return keep


def supervise(listener, peer, folder, digest, size, flags, local_modules):
    restart = folder / "restart.json"
    while True:
        with peer:
            result = launch(
                listener, peer, folder, digest, size, flags.copy(), local_modules
            )
        if result or not restart.is_file():
            return result
        flags = resume_flags(flags, json.loads(restart.read_text()))
        restart.unlink()
        listener.settimeout(120)
        peer, _ = listener.accept()
        digest, size = receive_descriptor(peer)


def receive_descriptor(peer):
    peer.settimeout(30)
    peer.sendall(b"reload\n")
    with peer.makefile("rb", buffering=0) as stream:
        descriptor = json.loads(stream.readline(256))
    if descriptor.get("error") == "accessibility":
        raise SystemExit(
            "On your Mac, allow Claudesaurus Rex in System Settings → Privacy & Security → Accessibility. Then retry in this pane."
        )
    digest, size = descriptor["digest"], descriptor["size"]
    if not 0 < size <= 64 * 1024 * 1024:
        raise ValueError("Unexpected bundle size")
    return digest, size


def request_panel(token):
    block = os.environ["REX_BLOCK"]
    env = os.environ.copy()
    env.pop("OSC7577_TOKEN", None)
    info = json.loads(
        subprocess.check_output(
            ["rex", "block", "inspect", "-s", block, block, "--json"],
            timeout=10,
            env=env,
        )
    )["block"]
    host = socket.gethostname().split(".")[0].lower()
    url = f"claudesaurus-rex://open/{host}/{info['host_id']}/{block}/{token}"
    print(f"\033]2;{pane_title(token)}\007", end="", flush=True)
    print(
        "Opening on your Mac… Choose Open if Rex asks to open Claudesaurus Rex.",
        flush=True,
    )
    result = subprocess.run(["rex", "open", url], timeout=15, env=env)
    if result.returncode:
        raise SystemExit(
            "Could not open the Mac helper. Run claudesaurus --setup on your Mac and check Rex Remote Control."
        )


def stop(*_):
    raise SystemExit


def main():
    args = sys.argv[1:]
    callback = local_modules = None
    if args[0] == "--local":
        _, callback, node, local_modules, *args = args
        os.environ["PATH"] = (
            str(Path(node).parent) + os.pathsep + os.environ.get("PATH", "")
        )
    inline = args[0] == "--inline"
    if inline:
        _, token, *flags = args
    elif args[0] == "--child":
        _, digest, size, node, local_modules, token, *flags = args
        if Path(node).is_absolute():
            os.environ["PATH"] = (
                str(Path(node).parent) + os.pathsep + os.environ.get("PATH", "")
            )
    else:
        token, digest, size, *flags = args
    if len(token) != 24 or not all(ch in "0123456789abcdef" for ch in token):
        raise SystemExit("Invalid session token")
    root = Path.home() / ".local/state/claudesaurus"
    root.mkdir(mode=0o700, parents=True, exist_ok=True)
    folder = root / ("native-" + token)
    folder.mkdir(mode=0o700)
    os.environ["NATIVE_TITLE"] = pane_title(token)
    signal.signal(signal.SIGHUP, stop)
    signal.signal(signal.SIGTERM, stop)
    try:
        with (
            TemporaryDirectory(dir=folder) as work,
            socket.socket(socket.AF_UNIX) as listener,
        ):
            endpoint = folder / "chat.sock"
            listener.bind(str(endpoint))
            listener.listen(2)
            listener.settimeout(120 if inline else 45)
            if inline:
                request_panel(token)
                try:
                    peer, _ = listener.accept()
                except TimeoutError:
                    raise SystemExit(
                        "No Mac helper connected. Check the Mac Rex host list and run claudesaurus --setup on your Mac."
                    )
            elif callback:
                peer = socket.socket(socket.AF_UNIX)
                peer.connect(callback)
            else:
                peer, _ = listener.accept()
            with peer:
                if inline:
                    digest, size = receive_descriptor(peer)
                before = termios.tcgetattr(0) if sys.stdin.isatty() else None
                try:
                    if before is not None:
                        tty.setraw(0)
                    try:
                        return supervise(
                            listener,
                            peer,
                            Path(work),
                            digest,
                            int(size),
                            flags,
                            local_modules,
                        )
                    except (OSError, SystemExit) as error:
                        if peer.fileno() != -1:
                            peer.sendall(
                                json.dumps(
                                    {"kind": "failed", "error": str(error)[:140]}
                                ).encode()
                                + b"\n"
                            )
                        raise
                finally:
                    if before is not None:
                        termios.tcsetattr(0, termios.TCSANOW, before)
    finally:
        (folder / "chat.sock").unlink(missing_ok=True)
        folder.rmdir()


if __name__ == "__main__":
    sys.exit(main())
