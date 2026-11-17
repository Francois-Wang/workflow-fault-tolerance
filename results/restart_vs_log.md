
server restart time against progress-log size (median of 7 starts)
| strategy | completed workflows in log | log records | log size (KB) | median restart (ms) | min-max (ms) |
|---|---|---|---|---|---|
| retry | 0 | 0 | 0 | 2.7 | 2.5-2.8 |
| retry | 1000 | 0 | 0 | 2.8 | 2.5-2.8 |
| retry | 10000 | 0 | 0 | 2.4 | 2.4-2.7 |
| retry | 100000 | 0 | 0 | 2.4 | 2.4-2.5 |
| retry | 300000 | 0 | 0 | 2.5 | 2.4-2.7 |
| dedup | 0 | 0 | 0 | 2.5 | 2.4-2.7 |
| dedup | 1000 | 1000 | 15 | 2.7 | 2.7-3.0 |
| dedup | 10000 | 10000 | 155 | 3.8 | 3.7-4.1 |
| dedup | 100000 | 100000 | 1649 | 14.5 | 14.3-15.1 |
| dedup | 300000 | 300000 | 5165 | 47.2 | 46.4-48.3 |
| steps | 0 | 0 | 0 | 3.0 | 2.7-3.6 |
| steps | 1000 | 4000 | 66 | 3.3 | 3.2-3.7 |
| steps | 10000 | 40000 | 699 | 8.0 | 7.9-8.1 |
| steps | 100000 | 400000 | 7378 | 51.6 | 50.6-56.0 |
| steps | 300000 | 1200000 | 23003 | 167.2 | 163.6-170.8 |
