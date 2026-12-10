
real workflows, one crash per workflow at a uniformly random time on its timeline; step durations from the Azure Functions 2019 trace (at least 1 ms, at most 230 s); 10000 workflows per cell
The timeline is the workflow's remote calls back to back; local work takes no time on it. The executor crashes when the call in flight at the crash time returns, after the sink has applied it.
cell = fraction of crashes that caused a violation (predicted: fraction of the timeline spent in calls the strategy cannot repair)

durations: orchestration_ms
| workload | retry | dedup | steps | steps-commit-first | steps-idem-cas | steps-idem-cas+app-keys |
|---|---|---|---|---|---|---|
| rocket-rides | 100.0% (100.0%) | 100.0% (100.0%) | 100.0% (100.0%) | 0.0% (0.0%) | 50.3% (50.3%) | 50.3% (50.3%) |
| money-transfer | 100.0% (100.0%) | 100.0% (100.0%) | 100.0% (100.0%) | 0.0% (0.0%) | 0.0% (0.0%) | 0.0% (0.0%) |
| compose-post | 83.7% (83.6%) | 83.7% (83.6%) | 33.1% (33.1%) | 0.0% (0.0%) | 33.1% (33.1%) | 0.0% (0.0%) |
| hotel-reserve | 49.4% (49.6%) | 49.4% (49.6%) | 49.4% (49.6%) | 0.0% (0.0%) | 49.4% (49.6%) | 0.0% (0.0%) |

durations: all_ms
| workload | retry | dedup | steps | steps-commit-first | steps-idem-cas | steps-idem-cas+app-keys |
|---|---|---|---|---|---|---|
| rocket-rides | 100.0% (100.0%) | 100.0% (100.0%) | 100.0% (100.0%) | 0.0% (0.0%) | 50.4% (50.5%) | 50.4% (50.5%) |
| money-transfer | 100.0% (100.0%) | 100.0% (100.0%) | 100.0% (100.0%) | 0.0% (0.0%) | 0.0% (0.0%) | 0.0% (0.0%) |
| compose-post | 83.6% (83.6%) | 83.6% (83.6%) | 33.4% (33.2%) | 0.0% (0.0%) | 33.4% (33.2%) | 0.0% (0.0%) |
| hotel-reserve | 49.2% (49.6%) | 49.2% (49.6%) | 49.2% (49.6%) | 0.0% (0.0%) | 49.2% (49.6%) | 0.0% (0.0%) |
