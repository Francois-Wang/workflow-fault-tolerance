
sustained rate: group commit, fsync on, 4 steps, in-process sink with no added effect delay, Poisson arrivals for 10s, then wait for every request to finish; seeds 1-3, strategies interleaved, median over seeds
| strategy | offered wf/s | sent per s | completed per s during arrivals | drain after arrivals stop (ms) | max in flight | p50 ms | p99 ms | max ms | p99 ms, first second | p99 ms, last second |
|---|---|---|---|---|---|---|---|---|---|---|
| retry | 25600 | 25595 | 25540 | 22 | 793 | 22.6 | 29.5 | 38.4 | 34.6 | 25.0 |
| retry | 102400 | 102363 | 102211 | 17 | 5274 | 23.5 | 43.6 | 75.2 | 37.2 | 49.0 |
| steps | 25600 | 25595 | 25406 | 69 | 2634 | 72.0 | 93.0 | 109.0 | 98.1 | 81.3 |
| steps | 102400 | 102363 | 101745 | 48 | 21916 | 72.7 | 221.1 | 368.3 | 129.7 | 224.2 |
| steps-idem-cas | 25600 | 25595 | 25416 | 65 | 3141 | 72.0 | 105.1 | 130.6 | 105.7 | 83.6 |
| steps-idem-cas | 102400 | 102363 | 97994 | 219 | 57757 | 187.4 | 600.6 | 939.8 | 459.7 | 637.8 |
