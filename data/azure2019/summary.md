# Azure Functions 2019 trace: derived numbers

Built by data/derive_azure2019.py from the 14 days of the trace.

| quantity | value |
|---|---|
| functions (any trigger, distinct over 14 days) | 72359 |
| orchestration-triggered functions | 5761 |
| applications with orchestration triggers | 758 |
| invocations, all functions | 12495810846 |
| invocations, orchestration-triggered | 175030507 (1.40%) |
| orchestration duration rows (function-days) | 44352 |

Invocation-weighted execution time (ms):

| quantile | orchestration | all functions |
|---|---|---|
| p10 | 2.5 | 4.5 |
| p25 | 4.1 | 23.5 |
| p50 | 33.3 | 128.3 |
| p75 | 443.1 | 392.6 |
| p90 | 1817.2 | 1659.1 |
| p99 | 34158.0 | 19041.4 |
| p99.9 | 178772.3 | 198542.8 |

Orchestration-triggered functions per application (apps with at least one):

| statistic | per application | weighted by invocations |
|---|---|---|
| p50 | 4 | 5 |
| p75 | 7 | 14 |
| p90 | 15 | 14 |
| p99 | 48 | 71 |
| max | 281 | |

Per-minute orchestration invocations (all apps): mean 8682, CV 0.58, peak/mean 4.77

Busiest orchestration app (aabc094798ed..., 14 functions): mean 1505.6 per minute, CV 2.25, peak/mean 10.88, minutes with zero 15771 of 20160
