task: EV-2
reproduction: full
cause: entries.go:56
confidence: confirmed

## Report
A total comes out too low when an amount has one decimal.

## Evidence
parseAmount("4.5") returns 405, and the report prints what it is given.

## Root cause
The digits after the point are read as whole cents, so 4.5 becomes 4.05.

## Test
A table test on parseAmount with 4.5, which wants 450.
