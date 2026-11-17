Failure-free, 1 client, 5 interleaved repetitions per cell. Values are median [min-max].

**fsync=true, length 2**

| strategy | throughput wf/s | p99 latency us | throughput relative to `steps` in the same repetition |
|---|---|---|---|
| retry | 250 [227-264] | 7068 [6196-8039] | 1.70 [1.39-1.89] |
| dedup | 197 [177-232] | 9910 [7892-11009] | 1.37 [1.20-1.58] |
| steps | 147 [139-164] | 12081 [11108-13226] | 1.00 [1.00-1.00] |
| steps-commit-first | 151 [125-167] | 12649 [9318-13908] | 1.01 [0.85-1.09] |
| steps-idem | 141 [131-153] | 13400 [11652-13946] | 0.93 [0.89-1.01] |

**fsync=true, length 4**

| strategy | throughput wf/s | p99 latency us | throughput relative to `steps` in the same repetition |
|---|---|---|---|
| retry | 134 [96-136] | 13355 [12155-14144] | 2.01 [1.70-2.62] |
| dedup | 116 [77-121] | 17066 [14113-19960] | 1.61 [1.52-2.12] |
| steps | 55 [48-79] | 23221 [20432-27018] | 1.00 [1.00-1.00] |
| steps-commit-first | 56 [43-79] | 24012 [19951-27053] | 0.94 [0.84-1.10] |
| steps-idem | 50 [48-69] | 24107 [21709-26991] | 0.88 [0.77-1.06] |

**fsync=true, length 8**

| strategy | throughput wf/s | p99 latency us | throughput relative to `steps` in the same repetition |
|---|---|---|---|
| retry | 60 [54-70] | 24939 [21065-27076] | 1.94 [1.72-2.14] |
| dedup | 62 [51-64] | 26754 [25594-27430] | 1.93 [1.70-1.99] |
| steps | 31 [28-38] | 39959 [36664-47896] | 1.00 [1.00-1.00] |
| steps-commit-first | 33 [32-40] | 39561 [32813-41607] | 1.12 [0.85-1.28] |
| steps-idem | 33 [30-34] | 43874 [43334-46108] | 1.04 [0.90-1.09] |

**fsync=false, length 2**

| strategy | throughput wf/s | p99 latency us | throughput relative to `steps` in the same repetition |
|---|---|---|---|
| retry | 314737 [283056-318167] | 6 [6-13] | 1.76 [1.56-1.82] |
| dedup | 228266 [222215-230328] | 11 [10-13] | 1.25 [1.23-1.32] |
| steps | 179162 [174802-183786] | 10 [9-10] | 1.00 [1.00-1.00] |
| steps-commit-first | 179749 [178011-184966] | 10 [10-10] | 1.00 [0.98-1.06] |
| steps-idem | 170149 [167418-174317] | 13 [12-16] | 0.97 [0.91-1.00] |

**fsync=false, length 4**

| strategy | throughput wf/s | p99 latency us | throughput relative to `steps` in the same repetition |
|---|---|---|---|
| retry | 165971 [152656-171455] | 11 [11-14] | 1.78 [1.64-1.92] |
| dedup | 138962 [111225-140585] | 18 [18-40] | 1.49 [1.28-1.52] |
| steps | 92335 [86822-94101] | 21 [20-27] | 1.00 [1.00-1.00] |
| steps-commit-first | 92335 [89599-93481] | 20 [20-22] | 0.99 [0.97-1.07] |
| steps-idem | 81414 [73261-90001] | 25 [22-30] | 0.94 [0.79-0.96] |

**fsync=false, length 8**

| strategy | throughput wf/s | p99 latency us | throughput relative to `steps` in the same repetition |
|---|---|---|---|
| retry | 88380 [87501-88482] | 23 [22-23] | 1.87 [1.84-1.93] |
| dedup | 78492 [74560-78721] | 25 [24-25] | 1.66 [1.63-1.67] |
| steps | 47166 [45867-47568] | 35 [34-37] | 1.00 [1.00-1.00] |
| steps-commit-first | 47440 [47193-47707] | 35 [34-35] | 1.01 [0.99-1.03] |
| steps-idem | 44785 [44001-45191] | 37 [36-38] | 0.95 [0.93-0.98] |

