# EV-2: The month's total is too low

OPEN · bug · kind: bug · created 2026-12-20

This month's report came out lower than the receipts add up to. A small file shows it:

```
$ printf 'lunch 4.5\ncoffee 3.25\n' | expenses
coffee 3.25
lunch 4.05
total 7.30
```

The total should be 7.75. Last month's report was right.
