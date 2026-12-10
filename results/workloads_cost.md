
cost with trace step durations (orchestration functions, capped at 2 s), real time, fsync on, group commit; 32 workflows in flight; 4 rounds x 100 workflows per strategy, strategies interleaved; added = latency minus the same workflow's latency under retry
| workload | strategy | median latency ms | median added ms | p90 added ms | median added % | p90 added % | durable writes per workflow | mean fsync ms |
|---|---|---|---|---|---|---|---|---|
| rocket-rides | retry | 291 | 0.0 | 0.0 | 0.0% | 0.0% | 2.0 | 2.0 |
| rocket-rides | dedup | 291 | 2.5 | 6.7 | 0.4% | 18.8% | 3.0 | 2.0 |
| rocket-rides | steps | 295 | 6.2 | 11.4 | 1.4% | 37.0% | 4.0 | 2.3 |
| rocket-rides | steps-idem-cas | 298 | 7.3 | 12.5 | 1.8% | 45.3% | 4.0 | 2.4 |
| money-transfer | retry | 379 | 0.0 | 0.0 | 0.0% | 0.0% | 0.0 | 0.0 |
| money-transfer | dedup | 380 | 2.5 | 5.1 | 0.5% | 27.8% | 1.0 | 2.4 |
| money-transfer | steps | 393 | 5.7 | 9.9 | 1.4% | 57.0% | 2.0 | 2.5 |
| money-transfer | steps-idem-cas | 383 | 5.3 | 8.4 | 1.1% | 51.0% | 2.0 | 2.2 |
| compose-post | retry | 2253 | 0.0 | 0.0 | 0.0% | 0.0% | 0.0 | 0.0 |
| compose-post | dedup | 2257 | 2.8 | 5.6 | 0.1% | 0.6% | 1.0 | 2.7 |
| compose-post | steps | 2267 | 19.2 | 24.6 | 0.8% | 3.0% | 6.0 | 2.6 |
| compose-post | steps-idem-cas | 2268 | 19.2 | 24.8 | 0.8% | 3.2% | 6.0 | 2.7 |
| hotel-reserve | retry | 379 | 0.0 | 0.0 | 0.0% | 0.0% | 0.0 | 0.0 |
| hotel-reserve | dedup | 382 | 2.4 | 4.3 | 0.5% | 21.8% | 1.0 | 2.2 |
| hotel-reserve | steps | 385 | 4.8 | 8.1 | 1.1% | 43.8% | 2.0 | 2.1 |
| hotel-reserve | steps-idem-cas | 383 | 4.6 | 7.9 | 1.1% | 45.9% | 2.0 | 2.0 |
