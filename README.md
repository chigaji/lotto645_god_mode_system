# lotto645_god_mode_system

Research-oriented Go engine for Korea Lotto 6/45 historical analysis, full-combination filtering, calibrated probabilistic scoring, and structural Monte Carlo ticket ranking.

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
- Classifies numbers separately as:
  - `hot`: highest 15-year frequency
  - `cold`: lowest 15-year frequency
  - `overdue`: longest current absence gap
- Scores candidates using:
  - long-term frequency
  - recency decay
  - Markov transitions
  - pair frequency
  - triple frequency
  - gap analysis
  - zone balance
  - Monte Carlo hit rate for `>= 3` matches
- Learns model weights through walk-forward historical calibration instead of fixed hand-tuned weights
- Uses a structural Monte Carlo generator that samples full 6-number draw geometry from historical profiles instead of only independent weighted number picks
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
GOCACHE=$(pwd)/.gocache go run ./cmd/lotto645
```

## Useful flags

```bash
go run ./cmd/lotto645 \
  -draw 1214 \
  -workers 4 \
  -mc-trials 1000000 \
  -mc-candidates 10000 \
  -calibration-windows 12 \
  -calibration-stride 3 \
  -calibration-sample 500 \
  -calibration-mc-trials 500 \
  -calibration-blend 0.35
```

- `-draw`: latest draw to analyze
- `-workers`: number of worker goroutines
- `-mc-trials`: Monte Carlo simulations
- `-mc-candidates`: top structural candidates passed into Monte Carlo
- `-calibration-windows`: walk-forward windows used to fit model weights
- `-calibration-stride`: draw stride between calibration windows
- `-calibration-sample`: sampled filtered tickets per calibration window
- `-calibration-mc-trials`: structural Monte Carlo simulations per calibration window
- `-calibration-blend`: prior-weight share retained after calibration
- `-hot`: override hot-number classification
- `-cold`: override cold-number classification
- `-overdue`: override overdue-number classification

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
Overdue: 12
Momentum: 3, 20, 33, 44, 45
Score: 63.68
```

## Build project 
```bash
GOCACHE=$(pwd)/.gocache go build ./...
```

## Notes

- By default, hot/cold/overdue sets are computed from history; overrides are optional.
- The engine approximates 15 years as the most recent 780 draws when enough history is available.
- Historical draw data is loaded from `https://smok95.github.io/lotto/results/all.json`.
- Calibration is performed with walk-forward backtesting over historical draws and converts observed feature lift into final ensemble weights.
- The Monte Carlo engine now samples whole-draw structure from historical profiles, then evaluates simulated hits through indexed triple subsets instead of scanning every candidate.
- The default calibration budget is intentionally moderate for practical runtimes; increase `-calibration-windows` or `-calibration-sample` when you want heavier research passes.
- The default Monte Carlo candidate cap is also intentionally moderate; raise `-mc-candidates` for heavier research runs.
