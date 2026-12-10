
real workflows: one failure per run at every fault point (experiment 1 matrix); cell = failure points with any violation / all failure points
| workload | steps | retry | dedup | steps | steps-commit-first | steps-idem-cas | steps-idem-cas+app-keys |
|---|---|---|---|---|---|---|---|
| rocket-rides | 4 | **19/21** | **16/21** | **4/21** | **4/21** | **2/21** | **2/21** |
| money-transfer | 2 | **11/13** | **8/13** | **4/13** | **4/13** | 0/13 | 0/13 |
| compose-post | 6 | **23/29** | **20/29** | **4/29** | **8/29** | **4/29** | 0/29 |
| hotel-reserve | 2 | **7/13** | **4/13** | **2/13** | **2/13** | **2/13** | 0/13 |

which steps' effects are duplicated (D) or lost (M) at some failure point
| workload | strategy | duplicated | lost |
|---|---|---|---|
| rocket-rides | retry | create ride + audit record; Stripe charge; save charge ID, stage receipt job; send receipt email | - |
| rocket-rides | dedup | create ride + audit record; Stripe charge; save charge ID, stage receipt job; send receipt email | - |
| rocket-rides | steps | Stripe charge; send receipt email | - |
| rocket-rides | steps-commit-first | - | Stripe charge; send receipt email |
| rocket-rides | steps-idem-cas | send receipt email | - |
| rocket-rides | steps-idem-cas+app-keys | send receipt email | - |
| money-transfer | retry | withdraw; deposit | - |
| money-transfer | dedup | withdraw; deposit | - |
| money-transfer | steps | withdraw; deposit | - |
| money-transfer | steps-commit-first | - | withdraw; deposit |
| money-transfer | steps-idem-cas | - | - |
| money-transfer | steps-idem-cas+app-keys | - | - |
| compose-post | retry | shorten URLs (insert); store post (unique post_id); user timeline ($push); home timelines (ZADD) | - |
| compose-post | dedup | shorten URLs (insert); store post (unique post_id); user timeline ($push); home timelines (ZADD) | - |
| compose-post | steps | shorten URLs (insert); user timeline ($push) | - |
| compose-post | steps-commit-first | - | shorten URLs (insert); store post (unique post_id); user timeline ($push); home timelines (ZADD) |
| compose-post | steps-idem-cas | shorten URLs (insert); user timeline ($push) | - |
| compose-post | steps-idem-cas+app-keys | - | - |
| hotel-reserve | retry | make reservation (insert) | - |
| hotel-reserve | dedup | make reservation (insert) | - |
| hotel-reserve | steps | make reservation (insert) | - |
| hotel-reserve | steps-commit-first | - | make reservation (insert) |
| hotel-reserve | steps-idem-cas | make reservation (insert) | - |
| hotel-reserve | steps-idem-cas+app-keys | - | - |
