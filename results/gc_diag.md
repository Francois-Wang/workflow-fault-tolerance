
where a workflow's time goes under group commit (fsync on, 4 steps, closed loop, 1 s per run, 5 repetitions with strategies interleaved, medians shown)
| strategy | clients | wf/s | mean latency ms | sink: records/wf | sink: records per fsync | sink: mean fsync ms | sink: mean wait per record ms | progress: records/wf | progress: records per fsync | progress: mean fsync ms | progress: mean wait per record ms | latency predicted from waits, ms |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| retry | 1 | 136 | 7.4 | 4 | 1.0 | 1.79 | 1.83 | 0 | 0.0 | 0.00 | 0.00 | 7.3 |
| dedup | 1 | 119 | 8.4 | 4 | 1.0 | 1.66 | 1.71 | 1 | 1.0 | 1.46 | 1.51 | 8.4 |
| steps | 1 | 77 | 13.1 | 4 | 1.0 | 1.54 | 1.57 | 4 | 1.0 | 1.66 | 1.69 | 13.0 |
| retry | 32 | 1540 | 20.6 | 4 | 16.2 | 2.55 | 5.14 | 0 | 0.0 | 0.00 | 0.00 | 20.6 |
| dedup | 32 | 746 | 42.1 | 4 | 14.2 | 4.56 | 8.67 | 1 | 4.1 | 4.57 | 7.33 | 42.0 |
| steps | 32 | 525 | 60.4 | 4 | 10.7 | 4.74 | 7.56 | 4 | 10.5 | 4.69 | 7.41 | 59.9 |

fsync interference: each file gets a 40-byte write then fsync, in a tight loop, for 2 s
| files fsyncing at the same time | mean fsync ms (median of 3) | total fsyncs per second (median of 3) |
|---|---|---|
| 1 | 2.57 | 379 |
| 2 | 4.90 | 390 |
| 4 | 7.71 | 497 |
