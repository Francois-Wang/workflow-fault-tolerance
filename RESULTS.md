# Results: which recovery mechanism is sufficient for which failure?

All numbers below were produced (Go 1.26.2, Apple silicon Mac, 11 cores) on 2026-11-17, experiment 19 on 2026-11-30 and experiments 20–22 on 2026-12-04, by `go run . all` (experiments 1–4, in-process simulation), `go run . real` (experiments 5, 6, 8, 9 and 10, real server and sink processes killed with `SIGKILL`), `go run . perfrep` (experiment 7), `go run . load` (experiments 11 and 12), `go run . diag` (experiments 13 and 14) `go run . followups` (experiments 15–19) and `go run . workloads` (experiments 20–22, which read the trace-derived files in `data/azure2019/`). [reproduce.sh](reproduce.sh) runs all of them and writes every file in `results/`. Definitions are in [SPEC.md](SPEC.md). Correctness numbers in experiments 1, 2, 5, 9, 16 and 20 are deterministic; experiments 6, 15, 19 and 21 and all timing numbers depend on the machine and the run. The [Conclusions](#conclusions) section answers the research question.

## Summary

| Mechanism | Sufficient for | Not sufficient for | Failure-free cost per workflow of `n` steps |
|---|---|---|---|
| `retry` | a crash before the first effect | every failure after the first effect, including a lost reply and a repeated request | 0 progress writes |
| `dedup` | lost reply, repeated request, crash after the response record is saved | any crash between the first effect and the response record: the whole workflow reruns | 1 progress write |
| `steps` | everything above, plus any crash that falls after a step's commit and before the next effect | a crash between a step's effect and its commit: that one effect is applied twice | `n` progress writes |
| `steps-commit-first` (control) | — | a crash between a step's commit and its effect: that effect never happens, and the workflow still reports completion; a sink crash after applying an effect brings duplicates back (experiment 15) | `n` progress writes |
| `steps-idem` (improvement) | every injected failure with one executor per workflow at a time, including real `SIGKILL` of the server, of the sink, and of both at once | two executions of the same workflow overlapping and then crashing: the progress record overcounts and a step is skipped (experiment 19); a sink that records the key separately from the effect (experiments 9, 15); a retry or repeated request arriving after the sink has forgotten the key (experiments 10, 16) | `n` progress writes, plus one stored key per effect at the sink; 4–5% throughput without fsync, up to about 10% with fsync on short workflows |
| `steps-idem-cas` (refinement) | everything `steps-idem` covers, plus overlapping executions of the same workflow (experiment 19) | the sink-side limits of `steps-idem` still apply | same writes as `steps-idem`; throughput not measured separately |

The main result: **durable step tracking narrows the duplicate window from "the whole workflow" to "one step", but cannot close it.** Changing the order of commit and effect does not close it either; it turns the duplicate into a silently missing effect. The window closes only when the sink itself recognises a replayed step, here through a per-step idempotency key that the sink records atomically with the effect. That moves the atomic commit the problem needs from across two systems (engine progress and external effect) to inside one (the sink), and it moves the unbounded state from the engine's log to the sink's key table. Keys alone are still not enough when two executions of the same workflow overlap: both record the same step and the progress record overcounts. A conditional step commit is also needed (experiment 19).

Experiments 20–22 repeat the comparison on four workflows taken from real applications, with step durations from the Azure Functions 2019 trace. The answers hold. These workflows also show which real effects keys cannot reach, and that at real step durations step tracking costs a median 1–2% of latency rather than half the throughput ([Conclusions](#conclusions), points 6 and 8).

## Experiment 1: one failure, every failure point

One workflow of 3 steps, one injected failure, client retries until it gets a reply. Cell = duplicate effects / missing effects / incorrect completed responses. Every run recovered (the client eventually got a completed reply). Source: [results/failure_matrix.csv](results/failure_matrix.csv).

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

![failure matrix](results/failure_matrix.png)

What the table shows:

- **`retry`** is wrong at every point after the first effect. The damage grows with how far the workflow got: a lost reply after a fully successful run reapplies all 3 effects.
- **`dedup`** fixes exactly the last three rows (crash after the response is recorded, lost reply, repeated request). At every earlier point it behaves identically to `retry`, because the response record is only written at the end.
- **`steps`** is wrong only at `after_effect:i` and `before_commit:i`, and the damage is always exactly one duplicate, independent of workflow position.
- **`steps-commit-first`** is wrong at the complementary points (`after_commit:i`, `before_effect:i`), with one missing effect and a completed reply that hides it.
- **`steps-idem`** is correct at every point.

In `steps-commit-first`, the points `before_effect:i` and `after_commit:i` are the same window (commit done, effect not), and in `steps`, `after_effect:i` and `before_commit:i` are the same window. They are listed separately because the project brief names them separately.

### Traces

Every cell has a replayable trace in `traces/<strategy>__<point>.jsonl`. Four worth reading:

- [traces/retry__reply_lost.jsonl](traces/retry__reply_lost.jsonl) — the lost-reply duplicate: 3 effects, reply dropped, 3 more effects, client told value 6 instead of 3.
- [traces/dedup__after_effect_1.jsonl](traces/dedup__after_effect_1.jsonl) — dedup's crash window: no response record yet, so steps 0 and 1 run twice.
- [traces/steps__after_effect_1.jsonl](traces/steps__after_effect_1.jsonl) — the uncertain window: step 1's effect is applied, the crash prevents its commit, resume reapplies step 1.
- [traces/steps-idem__after_effect_1.jsonl](traces/steps-idem__after_effect_1.jsonl) — same crash; the sink sees key `wf-1/1` again, suppresses the effect and returns the recorded result.

## Experiment 2: random failures

10,000 workflows per row (seeds 1–5 × 2,000 workflows), 4 steps each. Every fault point, including the reply, fails independently with probability `p`; with probability `p` the client also sends a repeated request. Source: [results/random_faults.csv](results/random_faults.csv).

| strategy | p | duplicate effects | missing effects | incorrect responses | unrecovered | workflows with any violation |
|---|---|---|---|---|---|---|
| retry | 0.02 | 12,313 | 0 | 3,275 | 0 | 3,209 |
| dedup | 0.02 | 9,284 | 0 | 2,795 | 0 | 2,735 |
| steps | 0.02 | 1,660 | 0 | 1,522 | 0 | 1,491 |
| steps-commit-first | 0.02 | 0 | 1,580 | 1,522 | 0 | 1,491 |
| steps-idem | 0.02 | 0 | 0 | 0 | 0 | 0 |
| retry | 0.10 | 116,388 | 0 | 9,469 | 0 | 8,635 |
| dedup | 0.10 | 86,347 | 0 | 8,945 | 0 | 8,149 |
| steps | 0.10 | 9,457 | 0 | 6,240 | 0 | 5,688 |
| steps-commit-first | 0.10 | 0 | 7,621 | 6,240 | 0 | 5,688 |
| steps-idem | 0.10 | 0 | 0 | 0 | 0 | 0 |

- At `p = 0.02`, `dedup` removes only about a quarter of `retry`'s duplicates (12,313 → 9,284). Most failures land inside the workflow, where dedup offers nothing.
- `steps` cuts duplicates by 7.4× relative to `retry` at `p = 0.02` and 12.3× at `p = 0.10`, but still leaves 15% and 57% of workflows with a violation.
- `steps` and `steps-commit-first` have the same number of affected workflows here, because this experiment gives every fault point the same probability. That is an artefact of the injection method: experiment 6, where crashes arrive at arbitrary times, shows the two windows are very different in size.
- All strategies always recover under this model. Liveness is not what separates them; safety is.

These rates are high because every one of the fault points fails with probability `p`, so they should be read as a comparison between strategies, not as a prediction for a real deployment.

## Experiment 3: recovery cost

Crash at `after_effect` of the last step, sink latency 1 ms per effect, median of 15 runs. Recovery time is from the first failed request to the completed reply. Source: [results/recovery.csv](results/recovery.csv).

| strategy | n=2 | n=4 | n=8 | n=16 | extra effect attempts |
|---|---|---|---|---|---|
| retry | 2.3 ms | 4.6 ms | 9.3 ms | 18.5 ms | `n` |
| dedup | 2.3 ms | 4.6 ms | 9.3 ms | 18.5 ms | `n` |
| steps | 1.2 ms | 1.2 ms | 1.2 ms | 1.2 ms | 1 |
| steps-idem | 1.2 ms | 1.2 ms | 1.2 ms | 1.2 ms | 1 (suppressed by the sink) |
| steps-commit-first | ~0 | ~0 | ~0 | ~0 | 0 |

![recovery](results/recovery.png)

`retry` and `dedup` recovery grows linearly with workflow length because they redo everything. Step tracking recovers in the time of one step regardless of length. `steps-idem` recovers as fast as `steps`: it still makes the one extra call to the sink, which the sink answers from its key table. `steps-commit-first` recovers instantly at this particular crash point because every step is already recorded.

## Experiment 4: failure-free cost

Closed loop, no failures, both logs written to real files. With fsync on, every progress write and every sink write is followed by `fsync` (on macOS, Go issues `F_FULLFSYNC`, which costs several milliseconds). Each fsync-on configuration ran for 3 s, each fsync-off configuration for 0.5 s, once; experiment 7 repeats the measurement. Full table: [results/perf.md](results/perf.md), [results/perf.csv](results/perf.csv).

**fsync on, 1 client**

| strategy | throughput (wf/s) n=2 / 4 / 8 | p50 latency (ms) n=2 / 4 / 8 | p99 latency (ms) n=2 / 4 / 8 | progress writes per wf |
|---|---|---|---|---|
| retry | 198 / 99 / 49 | 5.9 / 11.9 / 23.9 | 7.4 / 13.3 / 26.9 | 0 |
| dedup | 136 / 75 / 46 | 7.9 / 13.5 / 25.2 | 11.0 / 15.6 / 28.6 | 1 |
| steps | 109 / 52 / 28 | 10.0 / 22.0 / 37.9 | 16.0 / 27.2 / 49.0 | n |
| steps-commit-first | 112 / 48 / 27 | 9.8 / 22.9 / 38.4 | 14.1 / 30.0 / 49.1 | n |
| steps-idem | 86 / 48 / 25 | 11.9 / 22.0 / 47.0 | 15.4 / 26.9 / 50.0 | n |

![perf](results/perf.png)

**fsync off, 1 client (CPU and buffered-write cost only)**

| strategy | throughput (wf/s) n=2 / 4 / 8 |
|---|---|
| retry | 285k / 168k / 85k |
| dedup | 221k / 137k / 80k |
| steps | 172k / 92k / 48k |
| steps-commit-first | 167k / 94k / 48k |
| steps-idem | 143k / 87k / 45k |

**Storage per workflow (fsync-off runs)**

| strategy | progress-store bytes n=2 / 4 / 8 | sink bytes n=2 / 4 / 8 |
|---|---|---|
| retry | 0 / 0 / 0 | 26 / 52 / 102 |
| dedup | 16 / 16 / 16 | 26 / 51 / 102 |
| steps | 36 / 71 / 140 | 26 / 51 / 100 |
| steps-idem | 36 / 71 / 140 | 55 / 110 / 216 |

What this shows:

- **Cost follows the number of durable writes.** A workflow does `n` sink writes in every strategy; `dedup` adds 1 progress write and step tracking adds `n`. With fsync on, step tracking has 1.8–1.9× lower throughput than `retry`, close to the 2× that doubling the fsync count predicts. `dedup`'s single extra write cost 6–31% in this run, less for longer workflows.
- **Storage:** `dedup` stores a constant ~16 bytes per workflow; step tracking stores ~18 bytes per step, growing linearly with workflow length.
- **The idempotency key adds no progress writes.** Its cost is at the sink: about 2.1× the sink bytes per effect in this record format (the key is stored next to a record that already names the workflow and step, so a tighter format would shrink this), plus a key lookup. Its time cost is measured in experiment 7.
- **Concurrency does not help with fsync on** in this default mode. At 8 clients, throughput is about the same as at 1 client (for example `steps` n=2: 112 vs 109 wf/s), because each log takes one lock and does one fsync per write. Experiment 11 adds group commit.

## Experiment 5: the failure matrix with a real process and real SIGKILL

The server runs as a separate OS process with its progress log on disk (fsync on every write) and reaches the sink over a Unix socket. At the named fault point the server sends itself `SIGKILL`; the harness sees the connection drop, starts a new server process, which rebuilds its state by replaying the on-disk log, and the client retries. Source: [results/real_matrix.csv](results/real_matrix.csv), traces in `traces-real/`.

**Result: all 85 cells (5 strategies × 17 failure points) give exactly the same oracle verdict as the in-process simulation. 70 server processes were killed.** The table in experiment 1 therefore holds for real process crashes. Example trace: [traces-real/steps__after_effect_1.jsonl](traces-real/steps__after_effect_1.jsonl), which records the killed pid, its exit status (`signal: killed`) and the replacement pid.

## Experiment 6: SIGKILL from outside at arbitrary times, concurrent clients

8 concurrent clients run 480 workflows of 6 steps against one server process; each effect takes 2 ms at the sink. The harness sends `SIGKILL` to the server every 20–60 ms (seeded schedule), so one crash aborts every in-flight workflow at once and lands wherever the server happens to be. Eight kill seeds per strategy, 3,840 workflows per strategy in total. fsync is off here to keep runs short; a process kill does not lose data already written to the file, so this does not affect correctness. Per-seed rows: [results/real_kill.md](results/real_kill.md), [results/real_kill.csv](results/real_kill.csv).

**Totals over 8 kill seeds**

| strategy | kills | workflows interrupted | duplicate effects | missing effects | workflows with any violation | unrecovered |
|---|---|---|---|---|---|---|
| retry | 281 | 1,986 | 7,433 | 0 | 1,912 | 0 |
| dedup | 290 | 2,021 | 7,752 | 0 | 1,948 | 0 |
| steps | 227 | 1,759 | 1,715 | 0 | 1,688 | 0 |
| steps-commit-first | 209 | 1,657 | 0 | 25 | 25 | 0 |
| steps-idem | 219 | 1,726 | 0 | 0 | **0** | 0 |

What this adds to the earlier experiments:

- **`steps-idem` stays correct** under asynchronous kills with many in-flight workflows: 0 violations in 3,840 workflows, 1,726 of them interrupted, across 8 seeds.
- **With a slow effect, nearly every interruption of `steps` produces a duplicate** (1,688 of 1,759 interrupted workflows, 96%). A kill usually arrives while the server is waiting for the sink, the sink still applies the effect, and the commit never happens. The uncertain window is as long as the effect call, not a few instructions.
- **`steps-commit-first` loses far fewer effects than `steps` duplicates** (25 workflows versus 1,688). Its bad window is only the gap between the commit and the request leaving for the sink; once the request is sent, the sink applies it even though the server has died. So the two orderings are not symmetric in practice: at-most-once fails rarely but silently, at-least-once fails often but visibly.
- `dedup` is no better than `retry` here; almost no kill lands after the response record is written.

**Recovery under real kills.** Source: [results/real_kill_recovery.csv](results/real_kill_recovery.csv). Recovery time is measured from the moment the restarted server is accepting requests to the completed reply, for workflows interrupted exactly once. The server restart itself (kill to accepting connections) had per-seed medians of 5.0–8.5 ms for every strategy.

| strategy | median recovery after restart: median of 8 seeds [min–max] | extra effect attempts per interrupted workflow |
|---|---|---|
| retry | 14.9 ms [14.8–14.9] | 3.7 |
| dedup | 14.9 ms [14.9–15.0] | 3.8 |
| steps | 9.4 ms [5.5–10.1] | 0.97 |
| steps-commit-first | 7.4 ms [5.2–7.9] | 0 (it skips the interrupted step) |
| steps-idem | 8.2 ms [7.1–10.0] | 0.95 (suppressed by the sink) |

Step tracking recovers in roughly half to two-thirds of the time of `retry` and `dedup` (a 6-step workflow takes about 12 ms of sink time) and redoes about one effect per interrupted workflow instead of nearly four. This agrees with experiment 3.

An earlier version of this experiment showed no recovery-time difference between strategies (all medians 11–15 ms). That run had two problems: another benchmark was running on the machine at the same time, and the server's log replay had a bug that made it quadratic in log size (found and fixed in experiment 8). The numbers above are from a rerun with the bug fixed and nothing else running. I did not isolate which of the two caused the earlier result.

## Experiment 7: repeated performance runs

Failure-free, 1 client, 5 repetitions per cell. Within each repetition the five strategies run back to back in rotated order, so drift in disk speed affects them alike, and each strategy's throughput is divided by that of `steps` in the same repetition. `steps-commit-first` does the same work as `steps` when nothing fails, so its ratio shows the noise floor. Values are median [min–max]. Each fsync-on run lasted 1 s and each fsync-off run 0.3 s. Full table: [results/perf_repeated.md](results/perf_repeated.md), per-run data: [results/perf_repeated.csv](results/perf_repeated.csv).

**Throughput relative to `steps` in the same repetition**

| strategy | fsync off, n=2 | fsync off, n=4 | fsync off, n=8 | fsync on, n=2 | fsync on, n=4 | fsync on, n=8 |
|---|---|---|---|---|---|---|
| retry | 1.79 [1.52–1.89] | 1.86 [1.84–1.89] | 1.88 [1.85–1.94] | 1.74 [1.47–1.76] | 1.73 [1.58–1.96] | 1.77 [1.68–2.22] |
| dedup | 1.26 [1.17–1.35] | 1.51 [1.30–1.54] | 1.67 [1.64–1.70] | 1.32 [1.13–1.36] | 1.64 [1.49–1.71] | 1.72 [1.60–2.29] |
| steps-commit-first (noise floor) | 1.00 [0.98–1.08] | 1.00 [0.86–1.01] | 1.00 [0.98–1.14] | 0.99 [0.97–1.03] | 1.04 [0.89–1.13] | 1.18 [0.97–1.32] |
| **steps-idem** | 0.95 [0.88–0.97] | 0.96 [0.95–0.97] | 0.96 [0.94–1.10] | 0.90 [0.86–0.94] | 0.92 [0.85–1.06] | 1.03 [0.79–1.10] |

**Median absolute throughput (workflows/s)**

| strategy | fsync off, n=2 / 4 / 8 | fsync on, n=2 / 4 / 8 |
|---|---|---|
| retry | 327k / 176k / 91k | 270 / 136 / 63 |
| dedup | 230k / 144k / 81k | 204 / 118 / 62 |
| steps | 181k / 95k / 48k | 156 / 72 / 32 |
| steps-idem | 168k / 90k / 46k | 139 / 68 / 32 |

What this settles:

- **Without fsync, the idempotency key costs about 4–5% of throughput** relative to `steps` (median ratios 0.95, 0.96, 0.96), against a noise floor of about ±1% in the median. This is the CPU and memory cost of the key lookup and the larger sink record.
- **With fsync, the key's cost is about 10% for 2-step workflows and not distinguishable from noise for longer ones.** At length 2 the ratio was 0.90 [0.86–0.94], below 1.0 in every repetition while the control stayed within 0.99 [0.97–1.03]. At lengths 4 and 8 the ratio range crosses 1.0 and the control varies about as much. I have not found why the key would cost more per workflow with fsync than without. An earlier run of this experiment, before the logging code changed, gave 0.93 [0.89–1.01] at the same setting, so this may be a small real cost that the earlier run's noise hid.
- **Step tracking costs 1.7–1.9× in throughput relative to `retry`** in both modes, consistent with doubling the number of durable writes per step. `dedup` sits between and approaches `retry` as workflows get longer.
- p99 latency with fsync on (n=2 / 4 / 8): `retry` 6 / 12 / 24 ms, `steps` 11 / 20 / 48 ms, `steps-idem` 11 / 21 / 42 ms.

Five repetitions is still a small sample; the ranges above are min–max, not confidence intervals.

## Experiment 8: restart time against progress-log size

The progress log is pre-filled with synthetic records for already-completed 4-step workflows, in the store's own format. The measurement is from starting the server process to it accepting connections, median of 7 starts; after the first start one new workflow is run to check the server still works. Source: [results/restart_vs_log.csv](results/restart_vs_log.csv).

| completed workflows in the log | retry | dedup | steps |
|---|---|---|---|
| 0 | 2.7 ms | 2.5 ms | 3.0 ms |
| 1,000 | 2.8 ms | 2.7 ms (15 KB) | 3.3 ms (66 KB) |
| 10,000 | 2.4 ms | 3.8 ms (155 KB) | 8.0 ms (699 KB) |
| 100,000 | 2.4 ms | 14.5 ms (1.6 MB) | 51.6 ms (7.2 MB) |
| 300,000 | 2.5 ms | 47.2 ms (5.0 MB) | 167.2 ms (22.5 MB) |

- `retry` has nothing to replay, so its restart is a flat ~3 ms (process start).
- `dedup` and `steps` restart time grows linearly with the log: about 0.15 ms per 1,000 workflows for `dedup` and 0.55 ms per 1,000 for `steps`, which writes `n` records per workflow instead of one.
- **Durable state that is never truncated makes recovery slower over time.** Without checkpointing or log truncation this cost is unbounded; experiment 10 adds both. It is a second recovery cost of step tracking that the per-workflow measurements do not show.
- This experiment exposed a bug in my first replay code, which re-copied the remaining log for every record and so took 5.5 s for 100,000 records. It is fixed; the numbers above are after the fix.

## Experiment 9: the sink itself crashes

Until now the sink never failed. Here the sink is its own OS process with its state in an on-disk log, and it sends itself `SIGKILL` at a named point inside one effect; the workflow server never crashes. A supervisor restarts the sink, which rebuilds its state from its log, and the server keeps retrying the same effect call until the sink answers. Workflow length 3. Source: [results/sink_crash.csv](results/sink_crash.csv); each run's sink log is in `traces-sink/`.

Two versions of the idempotent sink are compared: one writes the effect and its key as **one** log record, the other writes the effect record and then a separate key record.

Cell = duplicate effects / missing effects / incorrect completed responses. "not reached" = that point does not exist in that sink, so nothing was killed.

| sink fault point | retry | dedup | steps | steps-commit-first | steps-idem, key written with effect | steps-idem, key written after effect |
|---|---|---|---|---|---|---|
| sink_before_apply:0–2 | ok | ok | ok | ok | ok | ok |
| sink_between_effect_and_key:0–2 | not reached | not reached | not reached | not reached | not reached | **1/0/1** |
| sink_after_apply:0–2 | **1/0/1** | **1/0/1** | **1/0/1** | **1/0/1** | ok | ok |

(Each row summarises steps 0, 1 and 2, which gave identical results.)

What this shows:

- **The lost-reply problem reappears one level down.** If the sink applies an effect and dies before answering, the caller cannot tell whether it happened. Every strategy without a key, including both step-tracking orderings, then applies that effect twice. No amount of engine-side progress tracking helps, because the engine never got an answer to record.
- **The idempotency key fixes it only if the sink records the key atomically with the effect.** A sink that writes the effect and then the key has its own uncertain window between the two writes, and a crash there produces the same single duplicate that plain `steps` produces. This confirms experimentally the assumption the earlier sections stated: the key must be recorded in the same atomic operation as the effect.
- In other words, `steps-idem` does not remove the need for an atomic commit; it moves it from "engine progress + external effect" (two systems, impossible to make atomic here) to "effect + key" inside the sink (one system, one log record).

## Experiment 10: checkpointing and log truncation

Experiment 8 showed restart time growing with the log. Here the server optionally writes a **checkpoint at startup**: after replaying the log it writes a compacted log to a temporary file, fsyncs it and atomically renames it over the old one. "Keep all" compacts each completed workflow to one record. "Keep last 10,000" also forgets all but the 10,000 most recently completed workflows. The first restart pays for writing the checkpoint; later restarts read the smaller log. Source: [results/checkpoint.csv](results/checkpoint.csv).

| strategy | mode | completed workflows | log before → after | first restart | later restarts (median of 6) |
|---|---|---|---|---|---|
| dedup | no checkpoint | 100,000 | 1.6 MB → 1.6 MB | 14.9 ms | 14.4 ms |
| dedup | checkpoint, keep all | 100,000 | 1.6 MB → 1.6 MB | 29.8 ms | 29.2 ms |
| dedup | checkpoint, keep last 10,000 | 100,000 | 1.6 MB → 166 KB | 19.6 ms | **5.8 ms** |
| dedup | no checkpoint | 300,000 | 5.2 MB → 5.2 MB | 51.6 ms | 47.3 ms |
| dedup | checkpoint, keep last 10,000 | 300,000 | 5.2 MB → 176 KB | 61.2 ms | **5.8 ms** |
| steps | no checkpoint | 100,000 | 7.4 MB → 7.4 MB | 52.2 ms | 51.2 ms |
| steps | checkpoint, keep all | 100,000 | 7.4 MB → 1.6 MB | 66.9 ms | 32.7 ms |
| steps | checkpoint, keep last 10,000 | 100,000 | 7.4 MB → 166 KB | 56.8 ms | **6.0 ms** |
| steps | no checkpoint | 300,000 | 23 MB → 23 MB | 187.6 ms | 165.3 ms |
| steps | checkpoint, keep all | 300,000 | 23 MB → 5.2 MB | 261.8 ms | 130.7 ms |
| steps | checkpoint, keep last 10,000 | 300,000 | 23 MB → 176 KB | 197.5 ms | **6.8 ms** |

Full table, including 10,000 workflows: [results/checkpoint.md](results/checkpoint.md).

- **Compaction alone helps step tracking but not dedup.** Step tracking's log shrinks about 4.5× (four step records become one), which cuts later restarts by 20–35%. Dedup already writes one record per workflow, so compaction cannot shrink it, and rewriting the whole file at every start doubles its restart time.
- **Only truncation bounds restart time.** Keeping the last 10,000 workflows holds later restarts at about 6 ms whatever the history.

**What truncation costs.** Truncation means forgetting. Four workflows were run with a checkpoint that keeps only the last 2, the server was restarted, and then the client repeated the request for a forgotten workflow and for a retained one (3-step workflows). Source: [results/checkpoint_expiry.csv](results/checkpoint_expiry.csv).

| strategy | repeat of a forgotten workflow | repeat of a retained workflow |
|---|---|---|
| dedup | **3 duplicate effects, 1 incorrect response** | ok |
| steps | **3 duplicate effects, 1 incorrect response** | ok |
| steps-idem | ok | ok |

A late repeated request for a forgotten workflow looks brand new to `dedup` and `steps`, so the whole workflow runs again. `steps-idem` survives only because **the sink still remembers the keys**: in this run the sink's key table never expires. So truncating the engine's log does not remove the unbounded state; with idempotency keys it moves to the sink. A real system has to choose a retention window and accept that requests repeated after that window can duplicate effects. This is a correctness-versus-storage trade-off, not something any of the mechanisms here eliminates. Experiment 16 measures it.

Here the checkpoint is taken only at startup, and old workflows are chosen by completion order. Experiment 17 checkpoints while running.

## Experiment 11: group commit

By default each durable write takes the log's lock and does its own fsync, so with fsync on, throughput does not grow with more clients (experiment 4). With **group commit**, concurrent writers add their records to a shared batch; one of them writes and fsyncs the batch, and every writer returns only after the fsync that covers its record. Each record is exactly as durable as before. The progress store and the sink each batch their own log. Workflow length 4, fsync on, closed loop, median of 3 one-second runs. Source: [results/group_commit.csv](results/group_commit.csv), [results/group_commit.md](results/group_commit.md).

| strategy | clients | throughput, one fsync per write (wf/s) | throughput, group commit (wf/s) | speed-up | p99, per write → group (ms) | fsyncs per workflow, per write → group |
|---|---|---|---|---|---|---|
| retry | 1 | 133 | 118 | 0.9× | 12 → 13 | 4.0 → 4.0 |
| steps | 1 | 42 | 42 | 1.0× | 29 → 29 | 8.0 → 8.0 |
| steps-idem | 1 | 45 | 43 | 1.0× | 29 → 26 | 8.0 → 8.0 |
| retry | 8 | 80 | 354 | 4.4× | 113 → 33 | 4.0 → 0.9 |
| dedup | 8 | 73 | 213 | 2.9× | 129 → 52 | 5.0 → 1.8 |
| steps | 8 | 62 | 134 | 2.2× | 168 → 72 | 8.0 → 3.0 |
| steps-idem | 8 | 53 | 126 | 2.4× | 167 → 72 | 8.0 → 3.0 |
| retry | 32 | 104 | 1,525 | 14.7× | 348 → 29 | 4.0 → 0.2 |
| dedup | 32 | 88 | 699 | 8.0× | 376 → 56 | 5.0 → 0.5 |
| steps | 32 | 61 | 498 | 8.2× | 631 → 77 | 8.0 → 0.8 |
| steps-idem | 32 | 63 | 509 | 8.1× | 713 → 77 | 8.0 → 0.7 |

- **Group commit removes most of the fsync cost under concurrency**: 8–15× more throughput and 5–12× lower p99 at 32 clients. With one client there is nothing to batch, so it changes nothing.
- **Step tracking still costs more than retries, and the gap widens with group commit.** At 32 clients `steps` reaches about a third of `retry`'s throughput, compared with about half at 1 client in the interleaved runs of experiment 7. Experiment 13 explains why: twice as many durable writes in sequence per workflow, and on this disk the two logs' fsyncs collide and take about twice as long each.
- **The idempotency key still costs nothing measurable**: `steps-idem` is within 6% of `steps` in every row, in both directions.
- **Caution on comparing strategies in this table.** Here each strategy's runs were done back to back, not interleaved with the other strategies, so drift in disk speed between strategies is not controlled. That is why the 1-client rows show `steps` 3.2× slower than `retry` (42 against 133 wf/s), while the interleaved runs in experiments 7 and 13 show 1.7–1.8×. The per-write and group-commit runs of the same strategy were interleaved, so the speed-up column is reliable. The 32-client gap of about 3× was confirmed by the interleaved runs in experiment 13.

## Experiment 12: request rate (open loop)

All earlier performance runs are closed-loop: a fixed number of clients, each waiting for its reply before sending again, so the load can never exceed what the system completes. Here requests arrive at a fixed average rate with Poisson inter-arrival times, whether or not earlier ones have finished, for 2 s, plus 1 s for stragglers. Latency is measured from each request's scheduled arrival, so it includes queueing. fsync on, workflow length 4, seeds 1–3 for the arrival times. "Completed" is the share of requests answered by the end of the run in the worst of the three seeds; latencies are the median over seeds. Source: [results/open_loop.csv](results/open_loop.csv), [results/open_loop.md](results/open_loop.md).

**one fsync per write**

| strategy | offered wf/s → | 25 | 50 | 100 | 200 | 400 | 800 |
|---|---|---|---|---|---|---|---|
| retry | completed (worst seed) | 100% | 100% | 100% | 39% | 12% | 3% |
|  | p50 ms | 11 | 11 | 49 | 139 | 750 | 1131 |
|  | p99 ms | 19 | 29 | 270 | 1836 | 2670 | 2843 |
| dedup | completed (worst seed) | 100% | 100% | 100% | 31% | 8% | 2% |
|  | p50 ms | 13 | 21 | 132 | 727 | 1199 | 1069 |
|  | p99 ms | 32 | 70 | 449 | 2151 | 2666 | 2742 |
| steps | completed (worst seed) | 100% | 100% | 42% | 11% | 3% | 0% |
|  | p50 ms | 30 | 53 | 916 | 1053 | 1240 | 1647 |
|  | p99 ms | 52 | 141 | 1853 | 2634 | 2606 | 2000 |
| steps-idem | completed (worst seed) | 100% | 100% | 34% | 6% | 0% | 0% |
|  | p50 ms | 31 | 80 | 1136 | 1402 | 1799 | 1699 |
|  | p99 ms | 64 | 228 | 2080 | 2722 | 2508 | 2399 |

**group commit**

| strategy | offered wf/s → | 25 | 50 | 100 | 200 | 400 | 800 |
|---|---|---|---|---|---|---|---|
| retry | completed (worst seed) | 100% | 100% | 100% | 100% | 100% | 100% |
|  | p50 ms | 10 | 11 | 13 | 16 | 22 | 22 |
|  | p99 ms | 14 | 27 | 25 | 27 | 26 | 28 |
| dedup | completed (worst seed) | 100% | 100% | 100% | 100% | 100% | 100% |
|  | p50 ms | 11 | 15 | 22 | 35 | 45 | 46 |
|  | p99 ms | 27 | 29 | 42 | 54 | 57 | 57 |
| steps | completed (worst seed) | 100% | 100% | 100% | 100% | 100% | 100% |
|  | p50 ms | 29 | 42 | 56 | 65 | 66 | 68 |
|  | p99 ms | 56 | 59 | 76 | 76 | 78 | 76 |
| steps-idem | completed (worst seed) | 100% | 100% | 100% | 100% | 100% | 100% |
|  | p50 ms | 24 | 48 | 61 | 63 | 67 | 66 |
|  | p99 ms | 48 | 71 | 76 | 77 | 79 | 82 |

What this shows:

- **Without group commit, every strategy has a hard capacity limit and collapses past it.** The highest offered rate at which every seed completed every request with p99 under 100 ms was 50 wf/s for `retry` and `dedup` and 25 wf/s for `steps` and `steps-idem`. Just above that, latency jumps from tens of milliseconds to seconds and most requests are still unanswered when the run ends. Step tracking's limit is about half of `retry`'s, matching its doubled number of durable writes.
- **Completions fall as the offered rate rises past capacity** (for example `retry`: 74 completed per second at 200 offered, fewer at 400 and 800). Experiment 14 explains why: with no admission control the disk keeps doing about the same number of writes per second, but spreads them across every workflow that has arrived, so few of them finish.
- **With group commit, all four strategies kept up with every rate tested, up to 800 wf/s, with p99 under 85 ms.** Latency rises a little with load and then levels off, because larger batches amortise each fsync over more records. Experiment 18 pushes this to 102,400 wf/s without reaching a limit.
- Under group commit, step tracking's p99 is about 50 ms higher than `retry`'s at 100 wf/s and above, and `steps-idem` stays within a few milliseconds of `steps`.
- The longest single fsync in any run was 94 ms.

An earlier single-seed run of this experiment showed `retry` completing only 73% of requests at 50 wf/s while completing all of them at 100 wf/s. That did not recur in any of the three seeds here. I suspected long fsync stalls and added the longest-fsync measurement to check, but the stalls observed here (at most 94 ms) are too short to explain a run where the median latency was over a second, so the cause of that one result is not identified.

## Experiment 13: why step tracking gains less from group commit

Experiment 11 left this open: with group commit at 32 clients, `steps` reached about a third of `retry`'s throughput, against about half with one client. Here each log records how long its fsyncs take, how many records each fsync covers, and how long each caller waits inside a commit. Fsync on, workflow length 4, group commit, 1 s per run, 5 repetitions with the strategies interleaved. Source: [results/gc_diag.csv](results/gc_diag.csv), [results/gc_diag.md](results/gc_diag.md).

| strategy | clients | wf/s | mean latency (ms) | durable waits per workflow | records per fsync | mean fsync (ms) | mean wait per record (ms) | latency predicted from waits (ms) |
|---|---|---|---|---|---|---|---|---|
| retry | 1 | 136 | 7.4 | 4 | 1.0 | 1.79 | 1.83 | 7.3 |
| steps | 1 | 77 | 13.1 | 8 | 1.0 | 1.54 (sink), 1.66 (progress) | 1.57, 1.69 | 13.0 |
| retry | 32 | 1,540 | 20.6 | 4 | 16.2 | 2.55 | 5.14 | 20.6 |
| dedup | 32 | 746 | 42.1 | 5 | 14.2 (sink), 4.1 (progress) | 4.56, 4.57 | 8.67, 7.33 | 42.0 |
| steps | 32 | 525 | 60.4 | 8 | 10.7, 10.5 | 4.74, 4.69 | 7.56, 7.41 | 59.9 |

**A workflow's time is almost entirely spent waiting for durable writes.** Latency predicted as (waits per workflow × mean wait per record) matches measured latency within 1% in every row. So any throughput gap comes from the number of waits or the length of each wait.

- **With 1 client, the gap is only the number of waits.** Step tracking waits for 8 durable writes per workflow instead of 4, each fsync takes about the same time, and its throughput is 1.8× lower.
- **With 32 clients, each wait also gets longer.** Step tracking's fsyncs take 4.7 ms against 2.55 ms for `retry`. 8 waits × 7.5 ms against 4 × 5.1 ms gives the 2.9× gap: 2× from twice as many waits, about 1.5× from each wait being longer.
- **The cause of the longer fsyncs is that this disk does not overlap fsyncs on two files.** A direct test (below) fsyncs one, two or four files in tight loops at the same time. With two files, each fsync takes 4.9 ms instead of 2.6 ms, and the total number of fsyncs per second barely rises (379 → 390). `retry` writes only to the sink's log, so it never competes with itself; `dedup` and `steps` keep two logs fsyncing at once.

| files fsyncing at the same time | mean fsync (ms) | total fsyncs per second |
|---|---|---|
| 1 | 2.57 | 379 |
| 2 | 4.90 | 390 |
| 4 | 7.71 | 497 |

Source: [results/fsync_interference.csv](results/fsync_interference.csv). A single writer alternating between two files is not slower than one writing to the same file (2.53 against 2.54 ms, [results/fsync_alternation.csv](results/fsync_alternation.csv)), so the cost comes from fsyncs overlapping in time, not from switching files.

- The same effect explains `dedup`: one extra durable write per workflow halves its throughput at 32 clients, because that write goes to a second file whose fsyncs collide with the sink's.
- **This part of the cost is an artefact of putting both logs on one laptop disk.** In a real deployment the effect sink is a different system on different storage, and its fsyncs would not collide with the engine's. The 2× from twice as many sequential waits would remain.
- My earlier guess in experiment 11 (two fsyncs in a row per step, and smaller batches) was half right: the number of waits accounts for 2×, but batch size matters only through fsync collisions, not directly.

An earlier, non-interleaved run of this diagnosis also showed slower fsyncs for `steps` with a single client (2.9 against 1.9 ms). The interleaved rerun above did not, so that was drift between runs.

## Experiment 14: why completions fall past capacity

Experiment 12 left this open: without group commit, once the offered rate passes capacity, the number of workflows completed per second goes **down** as the rate goes up. Here the same open-loop workload (one fsync per write, length 4, Poisson arrivals for 2 s plus 1 s grace, seeds 1–3) runs with and without an **admission limit** of at most 4 workflows in progress; extra requests wait in a queue before starting. Every durable write is counted, whether or not its workflow finished. Values are medians over the three seeds; "completed per s" divides by the full 3 s, so it reads below the offered rate even when nothing is lost. Source: [results/overload_diag.csv](results/overload_diag.csv), [results/overload_diag.md](results/overload_diag.md).

| strategy | admission | offered wf/s | completed per s | durable writes per s | writes per completed workflow | started but unfinished at end |
|---|---|---|---|---|---|---|
| retry | none | 100 | 64 | 256 | 4.0 | 0 |
| retry | none | 200 | 61 | 397 | 6.6 | 188 |
| retry | none | 400 | 25 | 391 | 15.7 | 704 |
| retry | none | 800 | 5 | 368 | 77.2 | 1,595 |
| retry | at most 4 | 200 | 96 | 385 | 4.0 | 4 |
| retry | at most 4 | 400 | 92 | 372 | 4.0 | 4 |
| retry | at most 4 | 800 | 87 | 350 | 4.0 | 4 |
| steps | none | 100 | 31 | 360 | 11.6 | 69 |
| steps | none | 200 | 18 | 349 | 19.3 | 314 |
| steps | none | 400 | 4 | 284 | 69.2 | 787 |
| steps | none | 800 | 1 | 254 | 295.2 | 1,620 |
| steps | at most 4 | 100 | 56 | 454 | 8.1 | 4 |
| steps | at most 4 | 200 | 53 | 429 | 8.1 | 4 |
| steps | at most 4 | 800 | 57 | 459 | 8.1 | 4 |

Rows at 25 and 50 wf/s, where both versions keep up, are in the full table.

**The disk keeps doing roughly the same amount of work; it is spread over too many workflows.** Without a limit, `retry` sustains 370–400 durable writes per second at every rate past capacity, but those writes go to every workflow that has arrived. Each workflow needs 4 writes in sequence and waits its turn behind all the others for each one, so at 800 wf/s about 1,600 workflows are started and unfinished, and 77 writes are spent per workflow that completes. With at most 4 workflows in progress, the same writes per second finish workflows one after another: completions stay at capacity (87–96 wf/s for `retry`, 53–57 for `steps`) at every offered rate, with exactly the minimum writes per completed workflow.

- For `steps` without a limit, the raw write rate also drops by about 30% at the highest rates (360 → 254 per second). Some throughput is therefore lost to contention among the thousands of waiting requests, not just to spreading. The admission limit recovers it (429–459 per second).
- **Admission control preserves throughput, not latency.** With the limit, extra requests wait in the queue, and the median latency of completed requests still rises to about 1 s at the highest rates (full table). Keeping latency bounded would need the system to reject requests past capacity (load shedding), which I did not test.
- This does not affect correctness: no workflow produced a duplicate or missing effect in any run, because nothing crashed. It matters for recovery, though: after a crash under overload, every one of those started-but-unfinished workflows is interrupted at once.

## Experiment 15: server and sink crash in the same run

Experiments 6 and 9 killed either the server or the sink. Here both run as separate processes and the harness sends `SIGKILL` to each at independent random times, each every 20–60 ms (separately seeded). 8 concurrent clients run 480 workflows of 6 steps per seed; each effect takes 2 ms at the sink, before it is applied. Totals over seeds 1–5 (2,400 workflows per row). The kill counts are the kills the harness sent; a kill sent while that process was already down has no effect. Per-seed rows: [results/both_crash.csv](results/both_crash.csv).

| variant | server kills | sink kills | duplicate effects | missing effects | workflows with any violation | unrecovered |
|---|---|---|---|---|---|---|
| retry | 257 | 257 | 6,119 | 0 | 1,428 | 0 |
| dedup | 201 | 196 | 4,873 | 0 | 1,251 | 0 |
| steps | 162 | 158 | 976 | 0 | 942 | 0 |
| steps-commit-first | 148 | 144 | **7** | 211 | 218 | 0 |
| steps-idem, key written with effect | 171 | 165 | 0 | 0 | **0** | 0 |
| steps-idem, key written after effect | 171 | 166 | 7 | 0 | 7 | 0 |

- **`steps-idem` with the key written atomically stays correct with both processes crashing**: 0 violations in 2,400 workflows over 336 kills.
- **Writing the key separately fails here too, rarely** (7 workflows). Its bad window is the instant between two log writes, so random kills seldom hit it; experiment 9 shows deterministically that it exists.
- **`steps-commit-first` is no longer purely at-most-once.** With only the server crashing it never duplicated; here it duplicated 7 effects. A sink that dies after applying an effect but before replying makes the server retry the same call, so even a commit-before-effect engine applies it twice. Its missing effects also rose (211 across 218 workflows, against 25 in experiment 6), because while the sink is down the server sits retrying a call for a step it has already committed; a server kill during that wait loses the effect. Sink outages lengthen the at-most-once window.
- All variants recovered every workflow: crashing both processes does not cause liveness problems in this model.

## Experiment 16: how long the sink must keep keys

Experiment 10 showed that `steps-idem` survives very late repeated requests only because the sink never forgets a key. Here the sink forgets each key after a fixed window. The run is simulated and deterministic. Time is counted in ticks, one per new workflow. 20,000 workflows of 4 steps run per seed. 5% crash in the uncertain window (after an effect, before its commit) and the client retries later. 5% of completed workflows are repeated by the client later. Both delays are drawn from a heavy-tailed Pareto distribution: at least 50 ticks, median 89, with 2.7% above 1,000 ticks and 0.17% above 10,000. The engine keeps its records of the last 1,000 completed workflows, as with checkpoint truncation. Totals over seeds 1–3. Source: [results/retention.csv](results/retention.csv), [results/retention.md](results/retention.md).

| sink keeps keys for | crash retries | duplicates from crash retries (predicted) | late repeats | duplicate effects from late repeats | workflows with a duplicate | most keys held at once |
|---|---|---|---|---|---|---|
| no keys (plain `steps`) | 2,939 | 2,939 (2,939) | 2,820 | 328 | 3,021 | 0 |
| 100 ticks | 2,939 | 1,237 (1,279) | 2,820 | 328 | 1,319 | 420 |
| 1,000 ticks | 2,939 | 63 (81) | 2,820 | 328 | 145 | 4,025 |
| 10,000 ticks | 2,939 | 2 (5) | 2,820 | 24 | 8 | 40,018 |
| forever | 2,939 | 0 (0) | 2,820 | 0 | 0 | 80,000 |

The "predicted" column is the number of crash retries × the probability that a retry's delay exceeds the key window; it matches the measured duplicates closely.

- **A key window protects only retries that arrive within it.** A retry after an uncertain crash duplicates its step exactly when its delay exceeds the window. With a heavy-tailed retry delay, no finite window gives zero duplicates; each tenfold increase in the window cut them by 20–30× here, near the 16× the distribution predicts (10^1.2).
- **Late repeats of completed workflows duplicate only when both the engine and the sink have forgotten them.** With the engine keeping 1,000 workflows, a sink window of 100 or 1,000 ticks changes nothing for repeats (328 duplicate effects either way, about 2.9% of repeats × 4 effects). Only a sink window longer than the engine's retention helps.
- **Storage grows linearly with the window**: about 4 keys per tick of window (one per effect), so 40,000 keys for a 10,000-tick window and every key ever written when keys are kept forever.
- **The practical rule this gives:** the sink's key window has to cover the longest delay after which a client may still retry or repeat a request, and duplicates beyond that window are the price of bounded storage. A system can make the rule enforceable by having clients give up, rather than retry, after a fixed deadline that is shorter than the key window.

## Experiment 17: checkpointing while running

Experiment 10 checkpointed only at startup. Here the server checkpoints while it serves traffic: after every N progress commits, it waits for in-flight commits to finish, blocks new ones, writes the compacted log to a temporary file, fsyncs it, renames it over the live log and resumes. The log starts with 100,000 completed workflows (7.4 MB, as in experiment 8). 32 clients run step tracking (4 steps) with group commit and fsync on, for 5 s per run; 3 runs per mode, interleaved, medians shown. Source: [results/periodic_checkpoint.csv](results/periodic_checkpoint.csv).

| mode | wf/s | p50 (ms) | p99 (ms) | max (ms) | checkpoints per run | mean checkpoint (ms) | log at end | replay time of that log |
|---|---|---|---|---|---|---|---|---|
| no checkpoint | 457 | 70.4 | 99.0 | 109 | 0 | — | 7.3 MB | 83.8 ms |
| every 2,000 commits, keep all | 475 | 67.0 | 120.0 | 127 | 4 | 52.2 | 1.7 MB | 28.3 ms |
| every 2,000 commits, keep last 10,000 | 467 | 69.4 | 123.8 | 129 | 4 | 21.4 | 181 KB | 5.7 ms |
| every 500 commits, keep last 10,000 | 469 | 69.1 | 92.2 | 100 | 18 | 23.4 | 166 KB | 5.4 ms |

- **Checkpointing while running costs no measurable throughput** (457–475 wf/s, within run-to-run noise) and keeps the log, and therefore restart time, bounded: 166–181 KB and about 5.5 ms of replay with truncation, against 7.3 MB and 84 ms without.
- **Each checkpoint pauses all commits for its duration**: about 21–23 ms when keeping the last 10,000 workflows and 52 ms when keeping all of them. That pause shows up in tail latency at most: maximum latency stayed within 100–129 ms in every mode. Three runs are not enough to separate a p99 difference of this size from noise; the p99 column goes up for some checkpoint modes and down for another.
- Keeping every completed workflow makes each checkpoint more than twice as expensive and still leaves the log growing, so truncation, with the retention trade-off from experiment 16, is what bounds both restart time and checkpoint pauses.
- The checkpoint renames the new log over the old one but does not fsync the directory, which some file systems need for the rename itself to survive a power loss. Process crashes, the failure model here, are not affected.

## Experiment 18: how high the request rate can go with group commit

Experiment 12 found no capacity limit with group commit up to 800 wf/s. Here the same open-loop workload (fsync on, 4 steps, Poisson arrivals for 2 s plus 1 s grace, seeds 1–3) is pushed to 102,400 wf/s. The generator's actual sending rate is reported, to confirm the load was really offered. Source: [results/high_rate.csv](results/high_rate.csv), [results/high_rate.md](results/high_rate.md).

| strategy | offered wf/s | requests actually sent per s | completed (worst seed) | p50 (ms) | p99 (ms) |
|---|---|---|---|---|---|
| retry | 800 | 815 | 100% | 21.7 | 27.9 |
| retry | 12,800 | 12,843 | 100% | 21.6 | 29.9 |
| retry | 102,400 | 102,445 | 100% | 24.6 | 38.1 |
| steps | 800 | 815 | 100% | 66.9 | 93.6 |
| steps | 12,800 | 12,843 | 100% | 71.2 | 94.9 |
| steps | 102,400 | 102,445 | 100% | 79.1 | 112.0 |
| steps-idem | 800 | 815 | 100% | 69.0 | 76.3 |
| steps-idem | 12,800 | 12,843 | 100% | 72.5 | 97.6 |
| steps-idem | 102,400 | 102,445 | 100% | 81.9 | 149.7 |

Rows for 3,200, 25,600 and 51,200 wf/s are in the full table and fall between these.

- **No capacity limit was reached within 2-second bursts** (experiment 18b checks sustained load). At 102,400 wf/s, about 205,000 requests per run, every request in every seed completed, and median latency rose only a few milliseconds. With group commit, one fsync covers a batch of whatever has queued up during the previous fsync, so the cost per workflow falls as load rises. Latency is set by the number of fsyncs a workflow waits for in sequence (4 for `retry`, 8 for step tracking), not by the rate.
- **The 1,500 wf/s ceiling in experiment 11 was a property of the test, not the system.** A closed loop with 32 clients can never exceed 32 ÷ latency workflows per second, which with about 20 ms latency is about 1,600.
- I stopped at 102,400 wf/s. Beyond that the limit would be CPU and the load generator, not durable writes, which would no longer tell us anything about the recovery mechanisms. These workflows are tiny in-memory operations with no network hop, so the figure is an upper bound for this prototype, not an estimate for a real deployment.
- Step tracking's cost under group commit is latency, not throughput: its median latency is about 3× `retry`'s at every rate, the same sequence-of-waits effect explained in experiment 13. `steps-idem` stays within a few milliseconds of `steps` at the median; its p99 is higher in some rows (up to 150 ms against 112 ms), with only three seeds per cell.

### Experiment 18b: is the rate sustained?

Experiment 18's arrivals last only 2 s, so a burst could be absorbed during the 1 s drain without the system keeping up. Here arrivals last 10 s (Poisson, seeds 1–3, strategies interleaved, garbage collection forced between runs), and the run waits for every request to finish. It records completions while arrivals are still coming, the drain time after they stop, the number of workflows in flight (sampled every 50 ms), and latency for requests that arrived in the first and in the last second. Group commit, fsync on, 4 steps, in-process sink with no added effect delay. Medians over seeds. Source: [results/sustained_rate.csv](results/sustained_rate.csv), [results/sustained_rate.md](results/sustained_rate.md).

| strategy | offered wf/s | completed per s during arrivals | drain after arrivals stop | max in flight | p50 | p99 | p99, first second | p99, last second |
|---|---|---|---|---|---|---|---|---|
| retry | 25,600 | 25,540 | 22 ms | 793 | 22.6 ms | 29.5 ms | 34.6 ms | 25.0 ms |
| retry | 102,400 | 102,211 | 17 ms | 5,274 | 23.5 ms | 43.6 ms | 37.2 ms | 49.0 ms |
| steps | 25,600 | 25,406 | 69 ms | 2,634 | 72.0 ms | 93.0 ms | 98.1 ms | 81.3 ms |
| steps | 102,400 | 101,745 | 48 ms | 21,916 | 72.7 ms | 221.1 ms | 129.7 ms | 224.2 ms |
| steps-idem-cas | 25,600 | 25,416 | 65 ms | 3,141 | 72.0 ms | 105.1 ms | 105.7 ms | 83.6 ms |
| steps-idem-cas | 102,400 | 97,994 | 219 ms | 57,757 | 187.4 ms | 600.6 ms | 459.7 ms | 637.8 ms |

- At 25,600 wf/s all three strategies keep up: completions match arrivals, the backlog drains within about one workflow's latency, and tail latency does not grow during the run.
- At 102,400 wf/s, `retry` still keeps up comfortably. `steps` completes 99.4% of the offered rate while arrivals continue and drains quickly, but its p99 rises from about 130 ms to about 220 ms over the run, so it is close to its limit.
- `steps-idem-cas` at 102,400 wf/s completes about 96% of the offered rate while arrivals continue, holds about 58,000 workflows in flight and has a p99 that is still rising at the end of the run. Over the ten-second window it kept pace at 25,600 wf/s, while the 102,400 wf/s run showed a completion deficit and increasing tail latency, suggesting saturation. This compares `steps` with a variant that adds both the idempotency keys and the conditional commit, so it does not isolate the cost of either; and the runs use an in-process sink with no added effect delay, so the absolute rates describe this benchmark configuration only. Where the time goes at these rates was not profiled.
- Experiment 18's "no limit reached up to 102,400 wf/s" therefore holds for 2-second bursts only. Over 10 seconds, `retry` kept pace at 102,400 wf/s, `steps` nearly did, and `steps-idem-cas` fell behind.

## Experiment 19: overlapping executions of the same workflow

Experiments 1–18 always repeated a request **after** the first one had finished or crashed. In a real system a client that times out can resend while the first execution is still running, so two executors run the same workflow at once. This was found missing when the repository was reviewed, and it changes one of the main conclusions. In-process simulation, 4 steps, 2 ms per effect. Source: [results/overlap_scenarios.csv](results/overlap_scenarios.csv), [results/overlap_random.csv](results/overlap_random.csv), [results/overlap.md](results/overlap.md).

The fix tested here is a **conditional step commit** (`steps-idem-cas`): step `i` is recorded only if exactly `i` steps are already recorded, a compare-and-set on the step count. If another executor got there first, the commit records nothing and the executor continues from the recorded progress. It is combined with the idempotency keys of `steps-idem`.

**19a. Three fixed scenarios**, 20 repetitions each. Cell = duplicate effects / missing effects / incorrect completed responses, summed over the 20 repetitions.

| scenario | retry | dedup | steps | steps-commit-first | steps-idem | steps-idem-cas |
|---|---|---|---|---|---|---|
| second request 0.5 ms after the first, no crash | **80/0/40** | **80/0/40** | **80/0/40** | **60/0/40** | ok | ok |
| second request 5 ms after the first (during step 2), no crash | **80/0/40** | **80/0/40** | **40/0/40** | **20/0/21** | ok | ok |
| second request 0.5 ms after the first; both crash right after committing step 0; client retries | **40/0/20** | **40/0/20** | **20/20/20** | **0/20/20** | **0/20/20** | ok |

The counts are exact multiples of 20 in every cell but one, so these scenarios behave the same way on almost every run; they depend on timing, so they are not guaranteed to.

**19b. Random overlaps and crashes.** 1,000 workflows per seed, seeds 1–3. Half of the workflows get a second request at a random offset in [0, 8 ms). Each executor crashes at each fault point with probability 0.1, at most once. Afterwards the client retries until it gets a reply.

| strategy | workflows | overlapping | duplicate effects | missing effects | incorrect responses | workflows with any violation | workflows whose progress record overran |
|---|---|---|---|---|---|---|---|
| retry | 3,000 | 1,489 | 7,331 | 0 | 2,579 | 2,587 | 0 |
| dedup | 3,000 | 1,489 | 6,741 | 0 | 2,510 | 2,529 | 0 |
| steps | 3,000 | 1,489 | 2,368 | 97 | 1,777 | 1,788 | 340 |
| steps-commit-first | 3,000 | 1,489 | 396 | 1,525 | 1,576 | 1,576 | 356 |
| steps-idem | 3,000 | 1,489 | 0 | **101** | **135** | **135** | 338 |
| steps-idem-cas | 3,000 | 1,489 | 0 | 0 | 0 | **0** | 0 |

All strategies recovered every workflow. On the 17 single-executor failure points of experiment 1, `steps-idem-cas` also has no violation, so the conditional commit does not break anything the earlier experiments covered.

What this shows:

- **Idempotency keys stop duplicate effects from overlapping executors, but they do not protect the progress record.** Two executors that both finish step 0 both record it, so the record says two steps are done when only one is. Overlap alone is harmless with keys (rows 1 and 2 of 19a). The damage comes when something then trusts that inflated record: a later retry skips the step that was never run (a missing effect), or an executor reads a record that already counts `n` steps and replies "completed" while the last step is still in progress (an incorrect response with no missing effect). In 19b this happened to 135 of 3,000 workflows.
- **Request deduplication does not help with overlap**, because the response record is written only at the end and neither executor finds one when it starts.
- **The conditional commit closes this.** With it, only one executor can record each step, the progress record never overran, and there were 0 violations. It adds no durable writes, only a comparison under the store's lock. Its throughput cost was not measured separately.
- The same failure class exists in real workflow engines. Leases coordinate which executor owns a workflow instance, but a lease alone does not stop an executor that pauses, loses its lease and resumes; the protected resource has to reject stale operations, for example by checking fencing tokens. A conditional write on the progress record is such a check for the progress store; the conditional commit here is the simplest form of it.

## Experiments 20–22: workflows from real applications

Experiments 1–19 use one synthetic workflow: `n` steps, each "increment a counter" at one sink, each taking the same fixed time. Experiments 20–22 replace it with the request paths of four real applications and with step durations from a production trace. In-process simulation with the same strategies, fault points and progress store as before. Source: [workloads.go](workloads.go); the trace-derived inputs are in [data/azure2019/](data/azure2019/summary.md).

**The workflows.** Each was read from the application's source code or from the article that describes it. A step's kind says what happens when it is repeated:

- *local*: a write to the application's own database, the one that also holds the progress record. With step tracking, the write and the step record commit in one transaction, as in Rocket Rides' "atomic phases".
- *append*: an external write that is not idempotent: a charge, a row inserted without a unique key, a MongoDB `$push`, an email.
- *upsert*: an external write keyed by an ID generated earlier in the same workflow, such as an insert under a unique index on `post_id` or a Redis `ZADD`. Repeating it with the same ID changes nothing; repeating it with a newly generated ID creates a second entity.
- *generate* and *read*: a call that returns a fresh ID, or a read. No effect.

| workflow | source | steps, in order (kind; idempotency key) |
|---|---|---|
| `rocket-rides` | ride request in Rocket Rides, the reference application of [brandur.org/idempotency-keys](https://brandur.org/idempotency-keys) (2017), code in `brandur/rocket-rides-atomic` | create ride + audit record (local); Stripe charge (append; Stripe honours keys); save charge ID and stage the receipt job (local); send receipt email (append; no key) |
| `money-transfer` | Temporal's money-transfer template, `temporalio/money-transfer-project-template-go` | withdraw (append; bank reference ID); deposit (append; bank reference ID) |
| `compose-post` | DeathStarBench social network, `ComposePostHandler.h` and the services it calls | unique post ID (generate); shorten URLs (append: insert; no key); look up creator (read); store post (upsert on `post_id`); user timeline (append: `$push`; no key); home timelines (upsert: `ZADD`) |
| `hotel-reserve` | DeathStarBench hotel reservation, frontend `reservationHandler` and `MakeReservation` | check user (read); make reservation (append: insert without a unique key) |

"No key" means two different things. At a database the developer runs (MongoDB here), the published application uses no key, but one could be added, for example a unique index on a request-and-step key. At a third-party API without keys (the email provider), the developer cannot add one. So the key-based strategy appears twice: `steps-idem-cas` uses keys only where the real sink honours them (the application as built), and `steps-idem-cas+app-keys` also adds them at the developer's own databases. Rocket Rides as published is close to `steps-idem-cas`: recovery points committed in the same transaction as the local writes, Stripe idempotency keys, and a lock on each request (experiment 21). Temporal records each completed activity in the workflow history and runs activities at least once; the template passes reference IDs that a real bank would use as keys (its mock bank accepts them but does not check them).

Two simplifications: DeathStarBench issues some calls concurrently, and they run here in the order the handler waits for them; and DeathStarBench's handler treats a duplicate-key error on the post insert as a failure, whereas here it counts as success, as a careful implementation would.

**Step durations.** Every step that makes a remote call takes a time drawn from the execution times of orchestration-triggered functions in the Azure Functions 2019 trace (Shahrad et al., USENIX ATC 2020): 5,761 functions in 758 applications, 175 million invocations over 14 days. Weighted by invocations, the median is 33 ms, p75 443 ms, p90 1.8 s and p99 34 s. The trace groups Durable Functions orchestrators (short dispatchers, about 30 ms at the median according to the paper) with the activities they call, so short durations are over-represented. A second distribution, all functions in the trace, has median 128 ms, p90 1.7 s and p99 19 s. Draws are floored at 1 ms (the trace reports whole milliseconds) and capped at 230 s (Azure Functions' HTTP response limit). Each draw is a deterministic function of (seed, workflow, step), so every strategy sees the same durations. The trace gives percentiles of 30-second averages, so its tails are narrower than per-invocation tails. It does not say which call is which, so every remote call draws from the same distribution. As context for the workflow lengths: an application with orchestration triggers has a median of 4 orchestration-triggered functions (p90 15), one or more orchestrators plus their activities.

### Experiment 20: which steps each strategy leaves exposed

**20a. Every failure point.** The experiment 1 matrix on each workflow: one failure per run at each fault point of each step, plus a lost reply and a repeated request; the client retries until it gets a reply. Deterministic. Cell = failure points with any violation / all failure points. Source: [results/workloads_matrix.md](results/workloads_matrix.md), [results/workloads_matrix.csv](results/workloads_matrix.csv).

| workflow | steps | retry | dedup | steps | steps-commit-first | steps-idem-cas | steps-idem-cas+app-keys |
|---|---|---|---|---|---|---|---|
| rocket-rides | 4 | **19/21** | **16/21** | **4/21** | **4/21** | **2/21** | **2/21** |
| money-transfer | 2 | **11/13** | **8/13** | **4/13** | **4/13** | 0/13 | 0/13 |
| compose-post | 6 | **23/29** | **20/29** | **4/29** | **8/29** | **4/29** | 0/29 |
| hotel-reserve | 2 | **7/13** | **4/13** | **2/13** | **2/13** | **2/13** | 0/13 |

Which steps' effects were duplicated (D) or lost (L) at some failure point:

| workflow | retry and dedup | steps | steps-commit-first | steps-idem-cas | steps-idem-cas+app-keys |
|---|---|---|---|---|---|
| rocket-rides | D: all four, including the ride record | D: charge, email | L: charge, email | D: email | D: email |
| money-transfer | D: withdraw, deposit | D: withdraw, deposit | L: withdraw, deposit | — | — |
| compose-post | D: URLs, post, user timeline, home timelines | D: URLs, user timeline | L: all four writes | D: URLs, user timeline | — |
| hotel-reserve | D: reservation | D: reservation | L: reservation | D: reservation | — |

**20b. A crash at a random time.** One crash per workflow at a uniformly random time on its timeline, the workflow's remote calls back to back with their trace durations. The executor crashes when the call in flight at that time returns, after the sink has applied it, as a request already sent would be (experiment 6 showed this with real `SIGKILL`). Local work takes no time on this timeline. Placing the crash on the timeline rather than with a wall-clock timer keeps the result deterministic and free of timer noise. The prediction for each workflow is the share of its timeline spent in calls whose interruption the strategy cannot repair, averaged over workflows. 10,000 workflows per cell, orchestration durations. Cell = fraction of crashes that caused a violation (predicted). Source: [results/workloads_crash.md](results/workloads_crash.md), [results/workloads_crash.csv](results/workloads_crash.csv).

| workflow | retry | dedup | steps | steps-commit-first | steps-idem-cas | steps-idem-cas+app-keys |
|---|---|---|---|---|---|---|
| rocket-rides | 100% (100%) | 100% (100%) | 100% (100%) | 0% (0%) | 50.3% (50.3%) | 50.3% (50.3%) |
| money-transfer | 100% (100%) | 100% (100%) | 100% (100%) | 0% (0%) | 0% (0%) | 0% (0%) |
| compose-post | 83.7% (83.6%) | 83.7% (83.6%) | 33.1% (33.1%) | 0% (0%) | 33.1% (33.1%) | 0% (0%) |
| hotel-reserve | 49.4% (49.6%) | 49.4% (49.6%) | 49.4% (49.6%) | 0% (0%) | 49.4% (49.6%) | 0% (0%) |

With durations from all functions in the trace instead, every cell is within 0.4 points of these.

What experiment 20 shows:

- **Three kinds of step that the synthetic counter lacks change which mechanism is enough.**
  - *Local writes are protected for free by step tracking.* Two of Rocket Rides' four steps write its own database. With step tracking they commit in the same transaction as the step record and were never duplicated or lost; under `retry` and `dedup` they were duplicated like any other effect (a second ride record).
  - *An idempotent write is safe to repeat only with a recorded ID.* `compose-post` stores the post under a unique `post_id` and adds it to followers' timelines with `ZADD`, both safe to repeat. Under `retry` and `dedup`, a rerun generates a new post ID, so a crash after the post is stored produces a second post. Step tracking records the generated ID, and those two steps were never duplicated. This is the determinism condition in the [Conclusions](#conclusions) (point 5) met in practice: generating an ID is not deterministic, so its result has to be recorded before any effect uses it.
  - *Keys protect only the sinks that honour them.* `money-transfer` is safe as built, because both banks take a reference ID. Rocket Rides as built still sends the receipt email twice at 2 of 21 failure points, and half of all random crashes during a ride request duplicate it, because the email provider takes no key. The developer can add keys at their own databases, which takes `compose-post` and `hotel-reserve` to zero, but not at a third-party API. (Rocket Rides sends the email from a staged job in a separate worker; the worker also sends and then marks the job done, so the window is the same.)
- **For random crashes, the mix of steps decides the rate, not the duration distribution.** The fraction of crashes that cause a violation is the share of a workflow's call time spent in unprotected calls. When every call draws from the same distribution, that share averages to the share of unprotected calls whatever the distribution is, which is why the two duration distributions give the same rates. Durations would matter if some calls were systematically slower than others (a payment API slower than a cache), which the trace cannot show.
- **Commit-first shows no violations here, but only because the window it leaves has zero width on this timeline.** It loses an effect when the crash falls after the commit and before the call is sent, which takes only local work. Experiment 20a shows that the loss is silent when it happens, and experiment 6 measured it with real kills.

### Experiment 21: client timeouts with trace durations

Experiment 19 created overlapping executions by sending a second request at a chosen offset. Here they arise only from the durations in the trace. The client re-sends its request each time a timeout passes without a reply, without cancelling the earlier execution, for at most 3 requests, and takes the first reply. There are no crashes. Timeouts are 1, 5, 29 and 60 s of trace time. 29 s is the default integration timeout of Amazon API Gateway, and 60 s is the activity timeout in Temporal's template. The run goes at 1/20 of trace speed (durations and timeouts both scaled), with workflows arriving 1 ms apart, 2,000 workflows per cell and orchestration durations. `steps-idem-cas+lock90` adds Rocket Rides' lock: a request locks the workflow (`IDEMPOTENCY_KEY_LOCK_TIMEOUT = 90` seconds in its `api.rb`), a request that finds the lock held gets 409 Conflict, and the client keeps waiting for the first reply. Cell = workflows with any violation / workflows that had two or more executions running at once; in parentheses, workflows whose progress record overran. Source: [results/workloads_timeout.md](results/workloads_timeout.md), [results/workloads_timeout.csv](results/workloads_timeout.csv).

| workflow | timeout | re-sent (predicted from trace) | retry | dedup | steps | steps-idem-cas | steps-idem+app-keys | steps-idem-cas+app-keys | steps-idem-cas+lock90 |
|---|---|---|---|---|---|---|---|---|---|
| rocket-rides | 1 s | 686 (682) | 686/685 | 684/684 | 685/685 (685) | 391/684 | 685/685 (685) | 391/685 | 0/0 |
| rocket-rides | 29 s | 51 (51) | 51/51 | 51/51 | 51/51 (51) | 26/51 | 51/51 (51) | 26/51 | 0/0 |
| rocket-rides | 60 s | 26 (26) | 26/26 | 26/26 | 26/26 (26) | 13/26 | 26/26 (26) | 13/26 | 5/10 |
| money-transfer | 1 s | 665 (662) | 665/664 | 663/663 | 665/665 (665) | 0/665 | 0/664 (663) | 0/663 | 0/0 |
| money-transfer | 29 s | 61 (61) | 61/61 | 61/61 | 61/61 (61) | 0/61 | 0/61 (61) | 0/61 | 0/0 |
| money-transfer | 60 s | 22 (22) | 22/22 | 22/22 | 22/22 (22) | 0/22 | 0/22 (22) | 0/22 | 0/14 |
| compose-post | 1 s | 1566 (1565) | 1566/1566 | 1565/1565 | 1409/1565 (1565) | 827/1565 | 411/1565 (1565) | 0/1565 | 0/0 |
| compose-post | 29 s | 191 (190) | 191/191 | 191/191 | 154/191 (191) | 61/191 | 34/191 (191) | 0/191 | 0/0 |
| compose-post | 60 s | 82 (82) | 82/82 | 82/82 | 64/82 (82) | 28/82 | 9/82 (82) | 0/82 | 11/42 |
| hotel-reserve | 1 s | 663 (662) | 663/663 | 663/663 | 663/663 (663) | 402/663 | 0/663 (663) | 0/662 | 0/0 |
| hotel-reserve | 29 s | 61 (61) | 61/61 | 61/61 | 61/61 (61) | 28/61 | 0/61 (61) | 0/61 | 0/0 |
| hotel-reserve | 60 s | 22 (22) | 22/22 | 22/22 | 22/22 (22) | 13/22 | 0/22 (22) | 0/22 | 5/14 |

The 5 s rows, in the source file, fall between the 1 s and 29 s rows.

What experiment 21 shows:

- **The duration tail alone produces overlapping executions.** With a 29 s timeout, 2.6–9.6% of workflows outlive it and get a second execution while the first is still running; with 60 s, 1.1–4.1%. `compose-post`, with six remote calls, is most exposed. The counts match the prediction from the trace within 1%, so the client logic adds nothing beyond the durations.
- **Without keys and a conditional commit, every such workflow is damaged.** Under `retry` and `dedup`, every overlapping workflow ended with a duplicate effect. Under `steps`, so did every one in three of the workflows and 78–90% in `compose-post`, and every overlapping workflow's progress record overran.
- **The conditional commit protects the record, not an effect that two executions send at once.** With keys where the real sinks have them (`steps-idem-cas`), `money-transfer` had no violations, but the other three still duplicated their unkeyed effects in 32–61% of overlapping workflows. The later execution starts a full timeout behind, so it often reaches a step after the first execution has recorded it, adopts that progress and skips the call. It duplicates the effect only when it starts an unkeyed call before the first execution records that step. Adding keys at the developer's own databases removes all of these for `compose-post` and `hotel-reserve`. Nothing removes them for Rocket Rides' email: 13 of 26 overlapping workflows at 60 s sent it twice.
- **Keys without the conditional commit fail here as in experiment 19.** With keys everywhere they can go but no conditional commit (`steps-idem+app-keys`), every overlapping workflow's progress record overran. `money-transfer` and `hotel-reserve` showed no violation yet, because nothing later trusted the inflated record. In `compose-post`, the second execution often generated its own post ID before the first had recorded one, so the post was stored twice (1,060 duplicate effects at 1 s), and 75 replies reported completion while effects were still missing. With the conditional commit, the second execution's record of the ID conflicts, and it adopts the recorded ID instead.
- **A lock prevents overlap only while it is valid.** With Rocket Rides' 90 s lock, every re-sent request within 90 s got 409 Conflict, and no workflow had overlapping executions at timeouts of 1, 5 and 29 s. At 60 s, the third request arrives 120 s after the first, finds the lock expired and takes it over while the first execution is still running: 10–42 workflows per workflow type overlapped, and the unkeyed effects were duplicated in 5–11 of them. A lock is a lease, so it has the limit described in experiment 19. It also has a cost not measured here: after a crash, the lock blocks every retry until it expires, which is why Rocket Rides runs a separate "completer" process to finish such requests.

### Experiment 22: what step tracking costs at real step durations

Experiments 4, 7 and 11 measured cost with effects that take no time or 2 ms, where durable writes dominate. Here every remote call takes its trace duration in real time, capped at 2 s to keep runs short (the cap removes the longest calls, so it can only overstate relative overhead). fsync is on with group commit, 32 workflows are in flight, and there are no failures. Each strategy runs the same 400 workflows with the same durations, in 4 rounds with strategies interleaved. So the added latency is measured per workflow: its latency minus the same workflow's latency under `retry`. A durable write is a write to the progress log; in `rocket-rides`, `retry` and `dedup` also write the two local steps to the application database, a log on the same disk. External calls do no I/O here, since their durations already include it. Source: [results/workloads_cost.md](results/workloads_cost.md), [results/workloads_cost_summary.csv](results/workloads_cost_summary.csv), per-workflow latencies in [results/workloads_cost.csv](results/workloads_cost.csv).

| workflow | strategy | median latency, ms | median added, ms | p90 added, ms | median added | p90 added | durable writes per workflow |
|---|---|---|---|---|---|---|---|
| rocket-rides | retry | 291 | — | — | — | — | 2 |
| rocket-rides | dedup | 291 | 2.5 | 6.7 | 0.4% | 19% | 3 |
| rocket-rides | steps | 295 | 6.2 | 11.4 | 1.4% | 37% | 4 |
| rocket-rides | steps-idem-cas | 298 | 7.3 | 12.5 | 1.8% | 45% | 4 |
| money-transfer | retry | 379 | — | — | — | — | 0 |
| money-transfer | dedup | 380 | 2.5 | 5.1 | 0.5% | 28% | 1 |
| money-transfer | steps | 393 | 5.7 | 9.9 | 1.4% | 57% | 2 |
| money-transfer | steps-idem-cas | 383 | 5.3 | 8.4 | 1.1% | 51% | 2 |
| compose-post | retry | 2,253 | — | — | — | — | 0 |
| compose-post | dedup | 2,257 | 2.8 | 5.6 | 0.1% | 0.6% | 1 |
| compose-post | steps | 2,267 | 19.2 | 24.6 | 0.8% | 3.0% | 6 |
| compose-post | steps-idem-cas | 2,268 | 19.2 | 24.8 | 0.8% | 3.2% | 6 |
| hotel-reserve | retry | 379 | — | — | — | — | 0 |
| hotel-reserve | dedup | 382 | 2.4 | 4.3 | 0.5% | 22% | 1 |
| hotel-reserve | steps | 385 | 4.8 | 8.1 | 1.1% | 44% | 2 |
| hotel-reserve | steps-idem-cas | 383 | 4.6 | 7.9 | 1.1% | 46% | 2 |

An fsync took 2.0–2.7 ms on average in these runs.

What experiment 22 shows:

- **At real step durations, step tracking costs about one durable write per step, and that is small next to a typical remote call.** It added a median of 4.6–19 ms per workflow (2.3–3.2 ms per step), 0.8–1.8% of the median workflow's latency. Experiments 4 and 7 found 1.7–1.9× lower throughput because their effects took no time, so durable writes were all the work there was. With trace durations, the same writes are a rounding error for most workflows.
- **Workflows made of very short calls still pay a lot.** About a quarter of the trace's calls take 4 ms or less. At the 90th percentile of relative overhead, step tracking added 37–57% to the two-call workflows. `compose-post`, with six calls, almost always contains a slow one, so its p90 stays at 3%.
- **Keys and the conditional commit cost nothing measurable here.** `steps-idem-cas` and `steps` differ by at most 1.2 ms in median added latency, within run-to-run noise.
- **Local writes cost nothing extra under step tracking.** In `rocket-rides`, each local write commits in the same transaction as its step record, so `steps` does 4 durable writes rather than the 6 it would need if the two local writes were separate.

These latencies come from one laptop's fsync. On storage with faster durable writes, the added latency would shrink in proportion.

## The targeted improvement

**Gap chosen:** the one-step uncertain window in `steps` (effect applied, commit lost), because experiments 1 and 2 show it is the only remaining source of error once step tracking is in place.

**Improvement:** the engine attaches the stable key `<workflow ID>/<step index>` to each effect, and the sink applies an effect and records its key in one atomic operation, returning the recorded result when it sees the key again.

**What it solves, precisely:** under the crash-restart, lost-reply and repeated-request failures in the spec, replaying a step never applies its effect twice. It does this by making the effect idempotent at the sink. It does not make the effect and the progress commit atomic; they are still separate operations and the crash between them still happens, it just becomes harmless.

**What it costs:** see experiments 4, 7 and 11. No additional progress writes, and one stored key per effect at the sink.

**What it relies on:** the sink must record each key atomically with its effect (experiment 9 shows a duplicate otherwise), it must store keys for as long as a replay is possible (experiments 10 and 16), only one executor may record each step (experiment 19 shows a skipped step otherwise, and adds a conditional commit to enforce it), the key must be stable across restarts (it is derived from durable IDs, not generated at run time), and a step must be deterministic so that a replay sends the same effect.

## Conclusions

The research question was: which recovery mechanism is sufficient for a given failure, and what correctness and performance costs does it impose? Across 22 experiments, the answers are:

1. **Retries alone are sufficient only for crashes before the first effect.** Every later failure, including a lost reply and a repeated request, reapplies effects, and the damage grows with how far the workflow got (experiments 1, 2, 6).
2. **Request deduplication is sufficient for lost replies and repeated requests, and nothing else.** Any crash before the response record is written reruns the whole workflow. Under random process kills it was no better than retries (experiments 1, 6, 15).
3. **Durable step tracking narrows the duplicate window to one step but cannot close it.** When the effect and the progress commit are separate operations, a crash between them leaves an uncertain outcome. With a real 2 ms effect call, 96% of interrupted workflows hit that window, because the window lasts as long as the call (experiments 1, 5, 6). This is the project's central boundary result: a durable progress log alone does not give exactly-once effects.
4. **Reordering the commit before the effect trades duplicates for silent losses.** It fails less often but reports success for work that never happened, and a crashing sink brings duplicates back (experiments 1, 6, 15).
5. **A per-step idempotency key honoured by the sink closes the window** when one executor runs each workflow at a time, with zero violations under every such injected failure: simulated crashes, real `SIGKILL` of the server, of the sink, and of both at once (experiments 1, 2, 5, 6, 9, 15). It holds only under four conditions, each demonstrated by an experiment that breaks it:
   - the sink must record the key **atomically with the effect** (experiments 9, 15);
   - the sink must keep the key **for as long as a client may still retry**; duplicates past the window follow the tail of the retry-delay distribution (experiments 10, 16);
   - only **one executor may record each step**. When a repeated request overlaps a running execution and either then crashes, keys alone let the progress record overcount, so a step is skipped or completion is reported early. A conditional step commit fixes it: 135 of 3,000 workflows had violations without it, 0 with it (experiment 19);
   - steps must be **deterministic**, so a replay sends the same effect (assumed throughout, not tested).

   In effect, the improvement does not remove the need for an atomic commit. It moves it from across two systems (engine progress and external effect), where it is impossible here, to inside one (the sink), where it is a single log record.
6. **Costs.**
   - Step tracking roughly halves throughput (1.7–1.9× fewer workflows per second in the interleaved runs) because it doubles the durable writes. Under concurrency on one disk the gap grows to about 3×, because the two logs' fsyncs collide (experiments 4, 7, 11, 13).
   - The idempotency key adds no engine writes. It costs about 4–5% throughput from CPU work, up to about 10% with fsync on short workflows, and about 2× the sink's bytes per effect (experiments 7, 11).
   - Durable state also slows restarts: restart time grows with the log until it is checkpointed and truncated (experiments 8, 10, 17). Truncation then shifts the retention problem to the sink's key table (experiment 16).
   - These ratios assume effects that take no time. With step durations from the Azure Functions trace, step tracking added a median of 1–2% to a workflow's latency (one durable write of 2–3 ms per step). Only workflows made of millisecond calls paid tens of percent (experiment 22).
7. **Two engineering findings matter as much as the recovery mechanism for performance.**
   - Group commit removes durable writes as the throughput limit: 8–15× more throughput at 32 clients, and no limit reached up to 102,400 requests per second in open loop. Step tracking's cost then shows up as latency (about 3× `retry`'s) rather than throughput (experiments 11, 12, 18).
   - Admission control keeps throughput at capacity under overload instead of letting it collapse (experiment 14).

   Neither affects correctness.
8. **On workflows from real applications, the answers hold, with refinements that the synthetic workflow could not show (experiments 20–22).**
   - Writes to the application's own database are protected by step tracking at no extra cost when they commit in the same transaction as the step record. Under `retry` and `dedup` they repeat like any other effect.
   - A naturally idempotent write, such as an insert under a unique ID, is safe to repeat only if the ID it uses was recorded. Re-running the step that generates the ID creates a second entity: under `retry` and `dedup`, and under overlapping executions without the conditional commit.
   - Keys protect only the sinks that honour them. As built, only the money transfer had no violation at any failure point. Compose-post and hotel reservation needed keys added at the developer's own databases. Rocket Rides' receipt email cannot be protected by any mechanism here, because the email provider takes no key: half of all random crashes during a ride request sent it twice.
   - The tail of real step durations is enough to cause overlapping executions. With a 29 s client timeout, 2.6–9.6% of workflows got a second execution while the first was still running. Keys with the conditional commit protected the record and every keyed effect. A lock like Rocket Rides' prevented the overlap only while the lock was valid.

## Limits of these results

- Experiments 1–4, 7, 11–14 and 16–19 run in one process (crashes, where there are any, are simulated); experiments 5, 6, 8, 9, 10 and 15 use real server or sink processes and `SIGKILL`. None covers power loss or machine failure, so torn writes and lost unsynced data are out of scope.
- The retention experiment (16) is simulated with time in ticks and a chosen delay distribution; real retry delays would have to be measured.
- Experiments 1–19 use a synthetic workload: the effect is "increment a counter by one", and every step is deterministic. A step whose effect depends on non-deterministic input would need its input recorded before the effect for a replay to be safe; experiment 20 shows this with a generated post ID.
- Experiments 20–22 take each workflow's steps from real code, but every external system is still simulated: effects are counters and sets in memory, not calls to Stripe, MongoDB or an email provider. Every remote call draws its duration from one distribution, because the trace does not say which call is which. The trace's "orchestration" group mixes orchestrators with activities, and its percentiles are of 30-second averages, so per-invocation tails are wider than the ones used here.
- Experiment 21 runs at 1/20 of trace speed in one process. Durations and timeouts scale together, but timer and scheduling noise does not; its re-send counts matched the prediction from the trace within 1%.
- Experiments 6, 15 and 19 depend on OS timing (kills at random times, overlapping executors), so their counts are not exactly reproducible; experiments 1, 2, 5, 9 and 16 are deterministic.
- Experiments 4 and 11 ran each strategy back to back rather than interleaved, so their cross-strategy ratios carry drift; experiments 7 and 13 repeat the comparison interleaved.
- Performance numbers come from one laptop (Apple silicon, macOS, where Go's fsync issues `F_FULLFSYNC`). Experiment 7 repeats each cell 5 times, experiments 11, 12, 14, 17 and 18 three times, and experiment 4 once. Linux was not tested.
- Experiment 13's explanation of the group-commit gap rests partly on how this laptop's disk handles concurrent fsyncs on two files; other storage may behave differently.
- The open-loop runs (experiments 12, 14 and 18) are short: 2 s of arrivals per cell. With group commit no capacity limit was reached up to 102,400 wf/s, a figure that reflects tiny in-memory workflows with no network hop.

## Future work

The questions the project set out to answer are answered, and every follow-up raised along the way has been carried out (experiments 5–19). Experiments 20–22 then checked the answers on workflows from real applications. What remains is outside the prototype's scope:

1. **Other platforms and storage.** Repeat the performance experiments on Linux and with the progress log and the sink on separate disks or machines. Experiment 13 shows part of step tracking's cost on this laptop comes from both logs sharing one disk.
2. **Real external systems.** Experiments 20–22 take workflow shapes from real applications, but the sinks are simulated. Running the same four workflows against Stripe's test mode, MongoDB and Redis would check the key and upsert semantics assumed here, and give per-service call durations instead of one distribution for every call.
3. **Real arrival patterns.** `data/azure2019/orchestration_minutes.csv` holds per-minute arrivals from the trace. The busiest Durable Functions application is idle for most of each day and then runs at about 12,000 invocations per minute for hours. Replaying such a pattern through the open-loop harness of experiments 12 and 14 would test admission control under a real load shape.
4. **Load shedding.** Experiment 14 shows admission control keeps throughput at capacity but not latency; rejecting requests past capacity would bound latency.
