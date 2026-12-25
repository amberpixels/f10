#!/usr/bin/env python3
"""answer.py <answer> <seconds> <command...>: runs a command on a terminal of its own.

The answer is typed once the command prints a question. It exits with the
command's code, or 124 when the time is up.
"""
import os
import pty
import select
import signal
import sys
import time

answer, limit, command = sys.argv[1], float(sys.argv[2]), sys.argv[3:]
pid, fd = pty.fork()
if pid == 0:
    os.execvp(command[0], command)

seen, typed, end = b"", False, time.time() + limit
while True:
    if time.time() > end:
        os.kill(pid, signal.SIGKILL)
        os.waitpid(pid, 0)
        sys.exit(124)
    if not select.select([fd], [], [], 0.2)[0]:
        # quiet after a question mark: the command is waiting
        if not typed and b"?" in seen[-200:]:
            os.write(fd, answer.encode() + b"\n")
            typed = True
        continue
    try:
        chunk = os.read(fd, 65536)
    except OSError:  # the terminal closed: the command ended
        break
    if not chunk:
        break
    seen += chunk
    sys.stdout.buffer.write(chunk)
    sys.stdout.flush()
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))
