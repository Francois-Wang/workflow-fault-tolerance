Failure-free, 1 client, 5 interleaved repetitions per cell. Values are median [min-max].

**fsync=true, length 2**

| strategy | throughput wf/s | p99 latency us | throughput relative to `steps` in the same repetition |
|---|---|---|---|
| retry | 270 [230-275] | 6161 [6086-8900] | 1.74 [1.47-1.75] |
| dedup | 204 [174-216] | 9876 [7344-12032] | 1.32 [1.13-1.36] |
| steps | 156 [155-159] | 10840 [10138-11014] | 1.00 [1.00-1.00] |
| steps-commit-first | 157 [152-160] | 10462 [10202-11079] | 0.99 [0.97-1.03] |
| steps-idem | 139 [137-145] | 11342 [10569-12096] | 0.90 [0.86-0.94] |

**fsync=true, length 4**

| strategy | throughput wf/s | p99 latency us | throughput relative to `steps` in the same repetition |
|---|---|---|---|
| retry | 136 [108-140] | 12051 [10858-12114] | 1.73 [1.58-1.96] |
| dedup | 118 [104-123] | 15042 [14034-15587] | 1.64 [1.49-1.71] |
| steps | 72 [63-81] | 19985 [19074-25410] | 1.00 [1.00-1.00] |
| steps-commit-first | 72 [65-80] | 23986 [21010-28693] | 1.04 [0.89-1.13] |
| steps-idem | 69 [64-72] | 21135 [20061-26118] | 0.92 [0.85-1.06] |

**fsync=true, length 8**

| strategy | throughput wf/s | p99 latency us | throughput relative to `steps` in the same repetition |
|---|---|---|---|
| retry | 63 [52-67] | 24093 [23392-26010] | 1.77 [1.68-2.22] |
| dedup | 62 [53-65] | 26992 [25990-28963] | 1.72 [1.60-2.29] |
| steps | 32 [27-39] | 47926 [37064-48048] | 1.00 [1.00-1.00] |
| steps-commit-first | 38 [31-42] | 40960 [35115-46178] | 1.19 [0.98-1.33] |
| steps-idem | 32 [27-35] | 42396 [39764-50907] | 1.03 [0.79-1.10] |

**fsync=false, length 2**

| strategy | throughput wf/s | p99 latency us | throughput relative to `steps` in the same repetition |
|---|---|---|---|
| retry | 326608 [282020-328468] | 6 [6-15] | 1.79 [1.52-1.89] |
| dedup | 229628 [211033-233163] | 15 [12-16] | 1.26 [1.17-1.35] |
| steps | 181047 [172767-184972] | 11 [10-12] | 1.00 [1.00-1.00] |
| steps-commit-first | 182453 [180300-186257] | 11 [10-12] | 1.00 [0.98-1.08] |
| steps-idem | 168306 [162639-176887] | 16 [13-17] | 0.95 [0.88-0.97] |

**fsync=false, length 4**

| strategy | throughput wf/s | p99 latency us | throughput relative to `steps` in the same repetition |
|---|---|---|---|
| retry | 176090 [173413-179969] | 12 [12-13] | 1.86 [1.84-1.89] |
| dedup | 143894 [123513-144467] | 18 [17-21] | 1.51 [1.30-1.54] |
| steps | 94891 [93547-95090] | 22 [22-23] | 1.00 [1.00-1.00] |
| steps-commit-first | 94863 [81822-96188] | 23 [22-25] | 1.00 [0.86-1.01] |
| steps-idem | 90227 [90092-92242] | 23 [23-25] | 0.96 [0.95-0.97] |

**fsync=false, length 8**

| strategy | throughput wf/s | p99 latency us | throughput relative to `steps` in the same repetition |
|---|---|---|---|
| retry | 90755 [81422-91151] | 23 [22-25] | 1.88 [1.85-1.94] |
| dedup | 81068 [69686-81224] | 25 [24-36] | 1.67 [1.64-1.70] |
| steps | 48362 [41992-48489] | 35 [35-77] | 1.00 [1.00-1.00] |
| steps-commit-first | 48433 [47179-48645] | 35 [34-36] | 1.00 [0.98-1.14] |
| steps-idem | 46161 [45648-46331] | 37 [37-39] | 0.96 [0.94-1.10] |

