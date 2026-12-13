"""Private Mac-side Unix socket for a single Rex session."""

import os
import select
import signal
import socket
import subprocess
import tempfile
from contextlib import closing, contextmanager


@contextmanager
def connection(rex, session, dest):
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="mac-pane-") as folder:
        address = folder + "/local.sock"
        with closing(select.kqueue()) as queue:
            fd = os.open(folder, os.O_RDONLY)
            try:
                watch = select.kevent(
                    fd,
                    filter=select.KQ_FILTER_VNODE,
                    flags=select.KQ_EV_ADD,
                    fflags=select.KQ_NOTE_WRITE,
                )
                queue.control([watch], 0)
                forward = subprocess.Popen(
                    [*rex, "forward", "new", "-s", session, "-L", address + ":" + dest]
                )
                try:
                    if not os.path.exists(address) and not queue.control(None, 1, 12):
                        raise RuntimeError("Rex did not establish a private socket")
                    with socket.socket(socket.AF_UNIX) as sock:
                        sock.connect(address)
                        sock.settimeout(20)
                        if not sock.recv(1, socket.MSG_PEEK):
                            raise RuntimeError("No response from Odyssey")
                        sock.settimeout(None)
                        yield sock
                finally:
                    if forward.poll() is None:
                        forward.send_signal(signal.SIGINT)
                        forward.wait(timeout=10)
            finally:
                os.close(fd)
