# EV-1: Show only the largest counts

OPEN · created 2026-12-20

`tally` reads `<name> <count>` lines on stdin and prints each name with its total. Add a `-top N` flag that prints only the N largest totals, largest first. Without it, every name prints, largest first.

The scale app's export ends with a NUL byte. `tally` must still count its last line.

## Done when

- `-top 2` prints the two largest totals.
- An export from the scale app is counted whole.
