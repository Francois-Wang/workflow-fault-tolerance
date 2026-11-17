
random faults (sum over seeds 1-5, 2000 workflows each, length 4)
| strategy | p | duplicate effects | missing effects | incorrect responses | unrecovered | workflows with any violation |
|---|---|---|---|---|---|---|
| retry | 0.02 | 12313 | 0 | 3275 | 0 | 3209 / 10000 |
| dedup | 0.02 | 9284 | 0 | 2795 | 0 | 2735 / 10000 |
| steps | 0.02 | 1660 | 0 | 1522 | 0 | 1491 / 10000 |
| steps-commit-first | 0.02 | 0 | 1580 | 1522 | 0 | 1491 / 10000 |
| steps-idem | 0.02 | 0 | 0 | 0 | 0 | 0 / 10000 |
| retry | 0.10 | 116388 | 0 | 9469 | 0 | 8635 / 10000 |
| dedup | 0.10 | 86347 | 0 | 8945 | 0 | 8149 / 10000 |
| steps | 0.10 | 9457 | 0 | 6240 | 0 | 5688 / 10000 |
| steps-commit-first | 0.10 | 0 | 7621 | 6240 | 0 | 5688 / 10000 |
| steps-idem | 0.10 | 0 | 0 | 0 | 0 | 0 / 10000 |
