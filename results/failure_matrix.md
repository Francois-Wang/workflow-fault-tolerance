Cell = duplicate effects / missing effects / incorrect completed responses. `ok` = 0/0/0. Workflow length 3.

| failure point | retry | dedup | steps | steps-commit-first | steps-idem |
|---|---|---|---|---|---|
| none | ok | ok | ok | ok | ok |
| before_effect:0 | ok | ok | ok | **0/1/1** | ok |
| after_effect:0 | **1/0/1** | **1/0/1** | **1/0/1** | ok | ok |
| before_commit:0 | **1/0/1** | **1/0/1** | **1/0/1** | ok | ok |
| after_commit:0 | **1/0/1** | **1/0/1** | ok | **0/1/1** | ok |
| before_effect:1 | **1/0/1** | **1/0/1** | ok | **0/1/1** | ok |
| after_effect:1 | **2/0/1** | **2/0/1** | **1/0/1** | ok | ok |
| before_commit:1 | **2/0/1** | **2/0/1** | **1/0/1** | ok | ok |
| after_commit:1 | **2/0/1** | **2/0/1** | ok | **0/1/1** | ok |
| before_effect:2 | **2/0/1** | **2/0/1** | ok | **0/1/1** | ok |
| after_effect:2 | **3/0/1** | **3/0/1** | **1/0/1** | ok | ok |
| before_commit:2 | **3/0/1** | **3/0/1** | **1/0/1** | ok | ok |
| after_commit:2 | **3/0/1** | **3/0/1** | ok | **0/1/1** | ok |
| before_complete_commit | **3/0/1** | **3/0/1** | ok | ok | ok |
| after_complete_commit | **3/0/1** | ok | ok | ok | ok |
| reply_lost | **3/0/1** | ok | ok | ok | ok |
| dup_request | **3/0/1** | ok | ok | ok | ok |
