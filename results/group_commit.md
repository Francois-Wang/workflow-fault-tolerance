
group commit: fsync on, 4 steps, closed loop, median of 3 one-second runs
| strategy | clients | throughput wf/s, one fsync per write | throughput wf/s, group commit | speed-up | p99 ms, per write | p99 ms, group | fsyncs per workflow, per write | fsyncs per workflow, group |
|---|---|---|---|---|---|---|---|---|
| retry | 1 | 133 | 118 | 0.9x | 12 | 13 | 4.0 | 4.0 |
| dedup | 1 | 84 | 77 | 0.9x | 15 | 16 | 5.0 | 5.0 |
| steps | 1 | 42 | 42 | 1.0x | 29 | 29 | 8.0 | 8.0 |
| steps-idem | 1 | 45 | 43 | 1.0x | 29 | 26 | 8.0 | 8.0 |
| retry | 8 | 80 | 354 | 4.4x | 113 | 33 | 4.0 | 0.9 |
| dedup | 8 | 73 | 213 | 2.9x | 129 | 52 | 5.0 | 1.8 |
| steps | 8 | 62 | 134 | 2.2x | 168 | 72 | 8.0 | 3.0 |
| steps-idem | 8 | 53 | 126 | 2.4x | 167 | 72 | 8.0 | 3.0 |
| retry | 32 | 104 | 1525 | 14.7x | 348 | 29 | 4.0 | 0.2 |
| dedup | 32 | 88 | 699 | 8.0x | 376 | 56 | 5.0 | 0.5 |
| steps | 32 | 61 | 498 | 8.2x | 631 | 77 | 8.0 | 0.8 |
| steps-idem | 32 | 63 | 509 | 8.1x | 713 | 77 | 8.0 | 0.7 |
