
restart time with checkpointing (first restart writes the checkpoint; later = median of 6 restarts after it)
| strategy | mode | completed workflows | log before (KB) | log after (KB) | first restart (ms) | later restarts (ms) |
|---|---|---|---|---|---|---|
| dedup | no checkpoint | 10000 | 155 | 155 | 3.7 | 4.0 |
| dedup | checkpoint, keep all | 10000 | 155 | 155 | 5.8 | 5.9 |
| dedup | checkpoint, keep last 10,000 | 10000 | 155 | 155 | 5.8 | 6.0 |
| dedup | no checkpoint | 100000 | 1649 | 1649 | 14.9 | 14.4 |
| dedup | checkpoint, keep all | 100000 | 1649 | 1649 | 29.8 | 29.2 |
| dedup | checkpoint, keep last 10,000 | 100000 | 1649 | 166 | 19.6 | 5.8 |
| dedup | no checkpoint | 300000 | 5165 | 5165 | 51.6 | 47.3 |
| dedup | checkpoint, keep all | 300000 | 5165 | 5165 | 118.7 | 111.2 |
| dedup | checkpoint, keep last 10,000 | 300000 | 5165 | 176 | 61.2 | 5.8 |
| steps | no checkpoint | 10000 | 699 | 699 | 8.1 | 7.7 |
| steps | checkpoint, keep all | 10000 | 699 | 155 | 9.8 | 5.9 |
| steps | checkpoint, keep last 10,000 | 10000 | 699 | 155 | 10.0 | 6.1 |
| steps | no checkpoint | 100000 | 7378 | 7379 | 52.2 | 51.2 |
| steps | checkpoint, keep all | 100000 | 7378 | 1649 | 66.9 | 32.7 |
| steps | checkpoint, keep last 10,000 | 100000 | 7378 | 166 | 56.8 | 6.0 |
| steps | no checkpoint | 300000 | 23003 | 23004 | 187.6 | 165.3 |
| steps | checkpoint, keep all | 300000 | 23003 | 5165 | 261.8 | 130.7 |
| steps | checkpoint, keep last 10,000 | 300000 | 23003 | 176 | 197.5 | 6.8 |

repeated request after a checkpoint that keeps only the last 2 completed workflows (4 workflows run, server restarted, then the request is repeated)
| strategy | repeat of a forgotten workflow | repeat of a retained workflow |
|---|---|---|
| dedup | **3 duplicate effects, 1 incorrect response** | ok |
| steps | **3 duplicate effects, 1 incorrect response** | ok |
| steps-idem | ok | ok |
