#!/usr/bin/env python3
"""Forward only a disposable Claude pane. Delay the observed terminal replies."""
import errno
import fcntl
import heapq
import json
import os
import pty
import re
import select
import signal
import sys
import termios
import time
import tty

log, osc_delay, da_delay, claude, *args = sys.argv[1:]
rules = {"osc-reply": float(osc_delay), "da1-reply": float(da_delay)}
out_frames = {
    "osc-query": rb"\x1b\]7501;\?(?:\x07|\x1b\\)",
    "da1-query": rb"\x1b\[(?:0)?c",
}
in_frames = {
    "osc-reply": rb"\x1b\]7501;\?[^\x07\x1b]*(?:\x07|\x1b\\)",
    "da1-reply": rb"\x1b\[\?[0-9;]+c",
}


def matcher(frames):
    return re.compile(b"|".join(b"(?P<" + name.replace("-", "_").encode() + b">" + rx + b")"
                                for name, rx in frames.items()))


def record(event, data=None):
    with open(log, "a") as fp:
        print(json.dumps({"ns": time.time_ns(), "mono": time.monotonic_ns(),
                          "event": event, "data": data}), file=fp)


# Keep a partial reply, including an ST split between its ESC and backslash.
partial_frame = re.compile(rb"\x1b(?:\]7501;\??[^\x07\x1b]*\x1b?|\]7501;?|\]750?|\]75?|\]7?|\]|\[[?>]?[0-9;]*|)\Z")


def scan(data, pattern, on_match):
    tail = partial_frame.search(data)
    pending = tail[0] if tail else b""
    return pattern.sub(on_match, data[:tail.start()] if tail else data), pending


child, master = pty.fork()
if child == 0:
    os.execv(claude, [claude, *args])
saved = termios.tcgetattr(0)
timer = []
counter = 0
forwarded = []
input_rx, output_rx = matcher(in_frames), matcher(out_frames)


def resize(*_):
    size = fcntl.ioctl(0, termios.TIOCGWINSZ, bytes(8))
    fcntl.ioctl(master, termios.TIOCSWINSZ, size)


def stop(signum, _):
    try:
        os.kill(child, signal.SIGHUP)
    except ProcessLookupError:
        pass
    raise SystemExit(128 + signum)


def observe_output(m):
    record(m.lastgroup.replace("_", "-"))
    return m[0]


def observe_input(m):
    global counter
    name = m.lastgroup.replace("_", "-")
    delay = rules[name]
    record(name + "-seen", {"delay_seconds": delay})
    if delay > 0:
        counter += 1
        heapq.heappush(timer, (time.monotonic() + delay, counter, name, m[0]))
        return b""
    forwarded.append(name)
    return m[0]


def write(fd, data):
    while data:
        data = data[os.write(fd, data):]


try:
    record("pids", {"relay": os.getpid(), "claude": child})
    tty.setraw(0)
    resize()
    signal.signal(signal.SIGWINCH, resize)
    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGHUP, stop)
    leftovers = {0: b"", master: b""}
    while True:
        while timer and timer[0][0] <= time.monotonic():
            _, _, name, frame = heapq.heappop(timer)
            write(master, frame)
            record(name + "-forward")
        timeout = max(0.0, timer[0][0] - time.monotonic()) if timer else None
        ready, _, _ = select.select([0, master], [], [], timeout)
        for fd in ready:
            try:
                raw = os.read(fd, 65536)
            except OSError as err:
                if err.errno != errno.EIO:
                    raise
                raw = b""
            if not raw:
                raise EOFError
            if fd == 0:
                data, leftovers[fd] = scan(leftovers[fd] + raw, input_rx, observe_input)
                write(master, data)
                for name in forwarded:
                    record(name + "-forward")
                forwarded.clear()
            else:
                data, leftovers[fd] = scan(leftovers[fd] + raw, output_rx, observe_output)
                write(1, data)
except EOFError:
    pass
finally:
    try:
        termios.tcsetattr(0, termios.TCSANOW, saved)
    finally:
        os.close(master)
_, status = os.waitpid(child, 0)
sys.exit(os.waitstatus_to_exitcode(status))
