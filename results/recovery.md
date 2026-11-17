
recovery after a crash at after_effect of the last step (sink latency 1ms, median of 15)
| strategy | length | median recovery (us) | effect attempts beyond the required ones |
|---|---|---|---|
| retry | 2 | 2279 | 2 |
| retry | 4 | 4587 | 4 |
| retry | 8 | 9321 | 8 |
| retry | 16 | 18529 | 16 |
| dedup | 2 | 2312 | 2 |
| dedup | 4 | 4622 | 4 |
| dedup | 8 | 9259 | 8 |
| dedup | 16 | 18479 | 16 |
| steps | 2 | 1156 | 1 |
| steps | 4 | 1167 | 1 |
| steps | 8 | 1170 | 1 |
| steps | 16 | 1169 | 1 |
| steps-commit-first | 2 | 2 | 0 |
| steps-commit-first | 4 | 2 | 0 |
| steps-commit-first | 8 | 3 | 0 |
| steps-commit-first | 16 | 5 | 0 |
| steps-idem | 2 | 1162 | 1 |
| steps-idem | 4 | 1163 | 1 |
| steps-idem | 8 | 1162 | 1 |
| steps-idem | 16 | 1160 | 1 |
