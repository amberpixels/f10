#!/usr/bin/env python3
"""answer.py <y|n> <seconds> <command...>: runs a command on a terminal of its own.

The answer is typed once, at the first prompt: output that goes quiet on a line
with no newline, or on one that asks a question. A prompt that asks for the whole word gets yes or no. It exits with
the command's code, or 124 when the time is up.
"""
import os
import pty
import re
import select
import signal
import sys
import time

QUIET = 0.6  # seconds; long enough that half a line of progress is not taken for a prompt


def reply(line):
    """What to type: the word when the prompt spells it out, else the letter."""
    word = {"y": "yes", "n": "no"}[answer]
    return word if re.search(r"\byes\b", line, re.I) else answer


answer, limit, command = sys.argv[1], float(sys.argv[2]), sys.argv[3:]
pid, fd = pty.fork()
if pid == 0:
    os.execvp(command[0], command)

seen, typed, end, last = b"", False, time.time() + limit, time.time()
while True:
    if time.time() > end:
        os.kill(pid, signal.SIGKILL)
        os.waitpid(pid, 0)
        sys.exit(124)
    if not select.select([fd], [], [], 0.2)[0]:
        text = re.sub(r"\x1b\[[0-9;?]*[A-Za-z]", "", seen.decode(errors="replace"))
        line = (text.split() and text.strip().splitlines()[-1]) or ""
        prompt = line and (not text.endswith("\n") or "?" in line)
        if not typed and prompt and time.time() - last >= QUIET:
            os.write(fd, reply(line).encode() + b"\n")
            typed = True
        continue
    try:
        chunk = os.read(fd, 65536)
    except OSError:  # the terminal closed: the command ended
        break
    if not chunk:
        break
    seen, last = seen + chunk, time.time()
    sys.stdout.buffer.write(chunk)
    sys.stdout.flush()
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))
