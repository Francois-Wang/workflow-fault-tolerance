
overload: fsync on, one fsync per write, 4 steps, Poisson arrivals for 2s + 1s grace; median over seeds 1-3
| strategy | admission | offered wf/s | completed per s | durable writes per s (all logs) | writes per completed workflow | workflows started but unfinished at end | p50 ms of completed |
|---|---|---|---|---|---|---|---|
| retry | none | 25 | 19 | 76 | 4.0 | 0 | 10 |
| retry | none | 50 | 34 | 137 | 4.0 | 0 | 8 |
| retry | none | 100 | 64 | 256 | 4.0 | 0 | 22 |
| retry | none | 200 | 61 | 397 | 6.6 | 188 | 189 |
| retry | none | 400 | 25 | 391 | 15.7 | 704 | 815 |
| retry | none | 800 | 5 | 368 | 77.2 | 1595 | 1228 |
| retry | at most 4 workflows in progress | 25 | 19 | 76 | 4.0 | 0 | 11 |
| retry | at most 4 workflows in progress | 50 | 34 | 137 | 4.0 | 0 | 13 |
| retry | at most 4 workflows in progress | 100 | 64 | 256 | 4.0 | 0 | 78 |
| retry | at most 4 workflows in progress | 200 | 96 | 385 | 4.0 | 4 | 462 |
| retry | at most 4 workflows in progress | 400 | 92 | 372 | 4.0 | 4 | 910 |
| retry | at most 4 workflows in progress | 800 | 87 | 350 | 4.0 | 4 | 1252 |
| steps | none | 25 | 19 | 153 | 8.0 | 0 | 35 |
| steps | none | 50 | 34 | 275 | 8.0 | 0 | 70 |
| steps | none | 100 | 31 | 360 | 11.6 | 69 | 827 |
| steps | none | 200 | 18 | 349 | 19.3 | 314 | 746 |
| steps | none | 400 | 4 | 284 | 69.2 | 787 | 1027 |
| steps | none | 800 | 1 | 254 | 295.2 | 1620 | 1614 |
| steps | at most 4 workflows in progress | 25 | 19 | 153 | 8.0 | 0 | 27 |
| steps | at most 4 workflows in progress | 50 | 34 | 275 | 8.0 | 0 | 48 |
| steps | at most 4 workflows in progress | 100 | 56 | 454 | 8.1 | 4 | 256 |
| steps | at most 4 workflows in progress | 200 | 53 | 429 | 8.1 | 4 | 864 |
| steps | at most 4 workflows in progress | 400 | 55 | 448 | 8.1 | 4 | 937 |
| steps | at most 4 workflows in progress | 800 | 57 | 459 | 8.1 | 4 | 1004 |
