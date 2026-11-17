
sink process killed with SIGKILL inside one effect (server never crashes). Cell = duplicate / missing / incorrect responses; 'not reached' = that point does not exist for this sink, so nothing was killed.
| sink fault point | retry | dedup | steps | steps-commit-first | steps-idem, sink records key with effect | steps-idem, sink records key after effect |
|---|---|---|---|---|---|---|
| sink_before_apply:0 | ok | ok | ok | ok | ok | ok |
| sink_before_apply:1 | ok | ok | ok | ok | ok | ok |
| sink_before_apply:2 | ok | ok | ok | ok | ok | ok |
| sink_between_effect_and_key:0 | not reached | not reached | not reached | not reached | not reached | **1/0/1** |
| sink_between_effect_and_key:1 | not reached | not reached | not reached | not reached | not reached | **1/0/1** |
| sink_between_effect_and_key:2 | not reached | not reached | not reached | not reached | not reached | **1/0/1** |
| sink_after_apply:0 | **1/0/1** | **1/0/1** | **1/0/1** | **1/0/1** | ok | ok |
| sink_after_apply:1 | **1/0/1** | **1/0/1** | **1/0/1** | **1/0/1** | ok | ok |
| sink_after_apply:2 | **1/0/1** | **1/0/1** | **1/0/1** | **1/0/1** | ok | ok |
