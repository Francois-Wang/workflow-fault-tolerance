
sink key retention: 20000 workflows of 4 steps, one per tick; 5% crash in the uncertain window and retry later; 5% are repeated later; delay ~ Pareto(min 50 ticks, shape 1.2); engine keeps the last 1000 completed workflows. Totals over seeds 1-3.
| sink keeps keys for (ticks) | crash retries | duplicates from crash retries (predicted) | late repeats | duplicate effects from late repeats | workflows with a duplicate | most keys held at once |
|---|---|---|---|---|---|---|
| no keys | 2939 | 2939 (2939) | 2820 | 328 | 3021 | 0 |
| 100 | 2939 | 1237 (1279) | 2820 | 328 | 1319 | 420 |
| 1000 | 2939 | 63 (81) | 2820 | 328 | 145 | 4025 |
| 10000 | 2939 | 2 (5) | 2820 | 24 | 8 | 40018 |
| forever | 2939 | 0 (0) | 2820 | 0 | 0 | 80000 |
