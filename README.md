# lotto645_god_mode_system

High-performance Go engine for Korea Lotto 6/45 historical analysis, full-combination filtering, probabilistic scoring, and Monte Carlo ticket ranking.

## Features

- Loads draw history through a stable public JSON dataset
- Generates all `8,145,060` Lotto 6/45 combinations
- Applies strict ticket filters:
  - exactly one carryover number from the latest draw
  - AC value `7-10`
  - odd/even of `3/3` or `4/2`
  - no more than two matching unit digits
  - low/high of `3/3` or `4/2`
  - exactly one consecutive pair
  - sum range `121-160`
  - minimum `2` hot, `1` cold, and `3` momentum numbers
- Scores candidates using:
  - long-term frequency
  - recency decay
  - Markov transitions
  - pair frequency
  - triple frequency
  - gap analysis
  - zone balance
  - Monte Carlo hit rate for `>= 3` matches
- Uses parallel combination evaluation
- Uses an indexed Monte Carlo path based on `3-of-6` subset lookups to make large simulation runs practical

## Module

```text
github.com/chigaji/lotto645_god_mode_system
```

## Requirements

- Go `1.23.6` or compatible `1.23.x`
- Network access for fetching historical draw data

## Run

```bash
GOCACHE=$(pwd)/.gocache go run .
```

## Useful flags

```bash
go run . \
  -draw 1214 \
  -workers 4 \
  -mc-trials 1000000 \
  -mc-candidates 50000 \
  -hot "12,34,38,27,1,13,33,45,18,16" \
  -cold "43,2,5,8,44"
```

- `-draw`: latest draw to analyze
- `-workers`: number of worker goroutines
- `-mc-trials`: Monte Carlo simulations
- `-mc-candidates`: top structural candidates passed into Monte Carlo
- `-hot`: override hot-number classification
- `-cold`: override cold-number classification

## Output

The CLI prints five ranked lines:

```text
Line A
Numbers: 3 12 20 33 44 45
Sum: 157
AC: 10
Odd/Even: 3/3
High/Low: 3/3
Hot: 12, 33, 45
Cold: 44
Momentum: 3, 20, 33, 44, 45
Score: 63.68
```

## Notes

- Default hot and cold overrides match the March 7, 2026 prompt configuration for draw `1214`.
- Historical draw data is loaded from `https://smok95.github.io/lotto/results/all.json`.
- The current Monte Carlo implementation evaluates simulated draws against candidate tickets through indexed triple subsets instead of a full candidate scan.
