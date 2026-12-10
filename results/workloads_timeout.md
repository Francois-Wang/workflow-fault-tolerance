
client timeouts: the client re-sends after each timeout without cancelling (at most 3 requests); step durations from the trace (orchestration functions, at least 1 ms, at most 230 s), at 1/20 speed; workflows arrive 1ms apart; no crashes; 2000 workflows per cell
cell = workflows with any violation / workflows that had two or more executions running at once (workflows whose progress record overran)
| workload | timeout | re-sent (predicted) | retry | dedup | steps | steps-idem-cas | steps-idem+app-keys | steps-idem-cas+app-keys | steps-idem-cas+lock90 |
|---|---|---|---|---|---|---|---|---|---|
| rocket-rides | 1 s | 686 (682) | 686/685 | 684/684 | 685/685 (685) | 391/684 | 685/685 (685) | 391/685 | 0/0 |
| rocket-rides | 5 s | 228 (228) | 228/228 | 228/228 | 228/228 (228) | 125/228 | 228/228 (228) | 125/228 | 0/0 |
| rocket-rides | 29 s | 51 (51) | 51/51 | 51/51 | 51/51 (51) | 26/51 | 51/51 (51) | 26/51 | 0/0 |
| rocket-rides | 60 s | 26 (26) | 26/26 | 26/26 | 26/26 (26) | 13/26 | 26/26 (26) | 13/26 | 5/10 |
| money-transfer | 1 s | 665 (662) | 665/664 | 663/663 | 665/665 (665) | 0/665 | 0/664 (663) | 0/663 | 0/0 |
| money-transfer | 5 s | 235 (234) | 235/235 | 235/235 | 235/235 (235) | 0/235 | 0/235 (235) | 0/235 | 0/0 |
| money-transfer | 29 s | 61 (61) | 61/61 | 61/61 | 61/61 (61) | 0/61 | 0/61 (61) | 0/61 | 0/0 |
| money-transfer | 60 s | 22 (22) | 22/22 | 22/22 | 22/22 (22) | 0/22 | 0/22 (22) | 0/22 | 0/14 |
| compose-post | 1 s | 1566 (1565) | 1566/1566 | 1565/1565 | 1409/1565 (1565) | 827/1565 | 411/1565 (1565) | 0/1565 | 0/0 |
| compose-post | 5 s | 701 (701) | 701/701 | 701/701 | 579/701 (701) | 265/701 | 132/701 (701) | 0/701 | 0/0 |
| compose-post | 29 s | 191 (190) | 191/191 | 191/191 | 154/191 (191) | 61/191 | 34/191 (191) | 0/191 | 0/0 |
| compose-post | 60 s | 82 (82) | 82/82 | 82/82 | 64/82 (82) | 28/82 | 9/82 (82) | 0/82 | 11/42 |
| hotel-reserve | 1 s | 663 (662) | 663/663 | 663/663 | 663/663 (663) | 402/663 | 0/663 (663) | 0/662 | 0/0 |
| hotel-reserve | 5 s | 235 (234) | 235/235 | 235/235 | 235/235 (235) | 121/235 | 0/235 (235) | 0/235 | 0/0 |
| hotel-reserve | 29 s | 61 (61) | 61/61 | 61/61 | 61/61 (61) | 28/61 | 0/61 (61) | 0/61 | 0/0 |
| hotel-reserve | 60 s | 22 (22) | 22/22 | 22/22 | 22/22 (22) | 13/22 | 0/22 (22) | 0/22 | 5/14 |
