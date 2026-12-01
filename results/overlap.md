
overlapping executions of one workflow (4 steps, 2ms per effect); 20 repetitions per cell; cell = duplicate / missing / incorrect responses, summed over repetitions
| scenario | retry | dedup | steps | steps-commit-first | steps-idem | steps-idem-cas |
|---|---|---|---|---|---|---|
| second request 0.5 ms after the first, no crash | **80/0/40** | **80/0/40** | **80/0/40** | **60/0/40** | ok | ok |
| second request 5 ms after the first (during step 2), no crash | **80/0/40** | **80/0/40** | **40/0/40** | **20/0/21** | ok | ok |
| second request 0.5 ms after the first; both crash right after committing step 0; client retries | **40/0/20** | **40/0/20** | **20/20/20** | **0/20/20** | **0/20/20** | ok |

random overlaps: 1000 workflows per seed, seeds 1-3; half get a second request at a random offset in [0, 8 ms); each executor crashes at each fault point with probability 0.1 (at most once); then the client retries until it gets a reply. Totals over seeds.
| strategy | workflows | overlapping | duplicate effects | missing effects | incorrect responses | unrecovered | workflows with any violation | workflows whose progress record overran |
|---|---|---|---|---|---|---|---|---|
| retry | 3000 | 1489 | 7331 | 0 | 2579 | 0 | 2587 | 0 |
| dedup | 3000 | 1489 | 6741 | 0 | 2510 | 0 | 2529 | 0 |
| steps | 3000 | 1489 | 2368 | 97 | 1777 | 0 | 1788 | 340 |
| steps-commit-first | 3000 | 1489 | 396 | 1525 | 1576 | 0 | 1576 | 356 |
| steps-idem | 3000 | 1489 | 0 | 101 | 135 | 0 | 135 | 338 |
| steps-idem-cas | 3000 | 1489 | 0 | 0 | 0 | 0 | 0 | 0 |

steps-idem-cas on the experiment 1 failure matrix (one executor, 17 failure points): 0 points with a violation
