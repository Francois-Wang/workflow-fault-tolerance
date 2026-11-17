
high request rates, group commit, fsync on, 4 steps, Poisson arrivals for 2 s + 1 s grace; median over seeds 1-3 (completed: worst seed)
| strategy | offered wf/s | requests sent per s (median) | completed (worst seed) | completed per s within the 3 s run (median) | p50 ms | p99 ms |
|---|---|---|---|---|---|---|
| retry | 800 | 815 | 100% | 543 | 21.7 | 27.9 |
| retry | 3200 | 3208 | 100% | 2138 | 22.0 | 30.1 |
| retry | 12800 | 12843 | 100% | 8556 | 21.6 | 29.9 |
| retry | 25600 | 25696 | 100% | 17118 | 23.3 | 34.3 |
| retry | 51200 | 51144 | 100% | 34066 | 23.5 | 40.7 |
| retry | 102400 | 102445 | 100% | 68225 | 24.6 | 38.1 |
| steps | 800 | 815 | 100% | 543 | 66.9 | 93.6 |
| steps | 3200 | 3208 | 100% | 2138 | 69.0 | 86.6 |
| steps | 12800 | 12843 | 100% | 8559 | 71.2 | 94.9 |
| steps | 25600 | 25696 | 100% | 16931 | 73.0 | 105.6 |
| steps | 51200 | 51144 | 100% | 34064 | 74.7 | 118.2 |
| steps | 102400 | 102445 | 100% | 68227 | 79.1 | 112.0 |
| steps-idem | 800 | 815 | 100% | 543 | 69.0 | 76.3 |
| steps-idem | 3200 | 3208 | 100% | 2138 | 69.5 | 83.5 |
| steps-idem | 12800 | 12843 | 100% | 8556 | 72.5 | 97.6 |
| steps-idem | 25600 | 25696 | 100% | 17117 | 72.9 | 152.5 |
| steps-idem | 51200 | 51144 | 100% | 34063 | 73.6 | 109.1 |
| steps-idem | 102400 | 102445 | 100% | 68231 | 81.9 | 149.7 |
