
periodic checkpoint while running: log starts with 100000 completed workflows; 32 clients, step tracking, 4 steps, group commit, fsync on, 5s per run; median of 3 interleaved runs
| mode | wf/s | p50 ms | p99 ms | max ms | checkpoints per run | mean checkpoint ms | longest checkpoint ms | log at end (KB) | replay time of final log (ms) |
|---|---|---|---|---|---|---|---|---|---|
| no checkpoint | 457 | 70.4 | 99.0 | 109 | 0 | 0.0 | 0.0 | 7518 | 83.8 |
| every 2,000 commits, keep all | 475 | 67.0 | 120.0 | 127 | 4 | 52.2 | 54.2 | 1699 | 28.3 |
| every 2,000 commits, keep last 10,000 | 467 | 69.4 | 123.8 | 129 | 4 | 21.4 | 26.7 | 181 | 5.7 |
| every 500 commits, keep last 10,000 | 469 | 69.1 | 92.2 | 100 | 18 | 23.4 | 30.1 | 166 | 5.4 |
