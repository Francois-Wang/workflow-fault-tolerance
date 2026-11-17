# Results: which recovery mechanism is sufficient for which failure?

All numbers below were produced on 2026-11-16 (Go 1.26.2, Apple silicon Mac, 11 cores) by `go run . all` (experiments 1–4, in-process simulation), `go run . real` (experiments 5, 6 and 8, real server process killed with `SIGKILL`) and `go run . perfrep` (experiment 7). Definitions are in [SPEC.md](SPEC.md). Correctness numbers in experiments 1, 2 and 5 are deterministic; experiment 6 and all timing numbers depend on the machine and the run.

## Summary

| Mechanism | Sufficient for | Not sufficient for | Failure-free cost per workflow of `n` steps |
|---|---|---|---|
| `retry` | a crash before the first effect | every failure after the first effect, including a lost reply and a repeated request | 0 progress writes |
| `dedup` | lost reply, repeated request, crash after the response record is saved | any crash between the first effect and the response record: the whole workflow reruns | 1 progress write |
| `steps` | everything above, plus any crash that falls after a step's commit and before the next effect | a crash between a step's effect and its commit: that one effect is applied twice | `n` progress writes |
| `steps-commit-first` (control) | — | a crash between a step's commit and its effect: that effect never happens, and the workflow still reports completion | `n` progress writes |
| `steps-idem` (improvement) | every injected failure in the model, including real `SIGKILL` | — (within this failure model) | `n` progress writes, plus one stored key per effect at the sink; 3–6% throughput without fsync, not measurable with fsync |

The main result: **durable step tracking narrows the duplicate window from "the whole workflow" to "one step", but cannot close it.** Changing the order of commit and effect does not close it either; it turns the duplicate into a silently missing effect. The window closes only when the sink itself recognises a replayed step, here through a per-step idempotency key.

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
| retry | 2.3 ms | 4.5 ms | 9.2 ms | 18.3 ms | `n` |
| dedup | 2.3 ms | 4.6 ms | 9.2 ms | 18.4 ms | `n` |
| steps | 1.2 ms | 1.1 ms | 1.2 ms | 1.2 ms | 1 |
| steps-idem | 1.2 ms | 1.2 ms | 1.2 ms | 1.2 ms | 1 (suppressed by the sink) |
| steps-commit-first | ~0 | ~0 | ~0 | ~0 | 0 |

![recovery](results/recovery.png)

`retry` and `dedup` recovery grows linearly with workflow length because they redo everything. Step tracking recovers in the time of one step regardless of length. `steps-idem` recovers as fast as `steps`: it still makes the one extra call to the sink, which the sink answers from its key table. `steps-commit-first` recovers instantly at this particular crash point because every step is already recorded.

## Experiment 4: failure-free cost

Closed loop, no failures, both logs written to real files. With fsync on, every progress write and every sink write is followed by `fsync` (on macOS, Go issues `F_FULLFSYNC`, which costs several milliseconds). Each fsync-on configuration ran for 3 s, each fsync-off configuration for 0.5 s, once. Full table: [results/perf.md](results/perf.md), [results/perf.csv](results/perf.csv).

**fsync on, 1 client**

| strategy | throughput (wf/s) n=2 / 4 / 8 | p50 latency (ms) n=2 / 4 / 8 | p99 latency (ms) n=2 / 4 / 8 | progress writes per wf |
|---|---|---|---|---|
| retry | 181 / 102 / 51 | 5.9 / 11.9 / 23.9 | 12.9 / 13.1 / 26.1 | 0 |
| dedup | 152 / 91 / 49 | 7.0 / 13.0 / 24.8 | 9.5 / 15.4 / 27.0 | 1 |
| steps | 112 / 56 / 27 | 8.9 / 17.1 / 34.0 | 13.1 / 33.4 / 73.0 | n |
| steps-commit-first | 113 / 42 / 29 | 8.1 / 24.0 / 34.0 | 12.9 / 33.9 / 48.1 | n |
| steps-idem | 102 / 43 / 24 | 11.8 / 24.0 / 46.2 | 13.9 / 29.0 / 52.0 | n |

![perf](results/perf.png)

**fsync off, 1 client (CPU and buffered-write cost only)**

| strategy | throughput (wf/s) n=2 / 4 / 8 |
|---|---|
| retry | 277k / 151k / 82k |
| dedup | 205k / 123k / 74k |
| steps | 149k / 85k / 45k |
| steps-commit-first | 163k / 84k / 45k |
| steps-idem | 152k / 80k / 37k |

**Storage per workflow (fsync-off runs)**

| strategy | progress-store bytes n=2 / 4 / 8 | sink bytes n=2 / 4 / 8 |
|---|---|---|
| retry | 0 / 0 / 0 | 26 / 51 / 102 |
| dedup | 16 / 16 / 16 | 26 / 51 / 102 |
| steps | 36 / 71 / 140 | 26 / 51 / 100 |
| steps-idem | 36 / 71 / 139 | 55 / 110 / 214 |

What this shows:

- **Cost follows the number of durable writes.** A workflow does `n` sink writes in every strategy; `dedup` adds 1 progress write and step tracking adds `n`. With fsync on, step tracking has 1.6–1.9× lower throughput than `retry`, close to the 2× that doubling the fsync count predicts. `dedup`'s single extra write costs 4–16% and shrinks as workflows get longer.
- **Storage:** `dedup` stores a constant ~16 bytes per workflow; step tracking stores ~18 bytes per step, growing linearly with workflow length.
- **The idempotency key adds no progress writes.** Its cost is at the sink: about 2.1× the sink bytes per effect in this record format (the key is stored next to a record that already names the workflow and step, so a tighter format would shrink this), plus a key lookup.
- **The time overhead of `steps-idem` over `steps` is not resolved by these runs.** With fsync on, `steps` and `steps-commit-first` do identical work yet differ by up to 25% (56 vs 42 wf/s at n=4), so the fsync-on gap between `steps` and `steps-idem` (102 vs 112, 43 vs 56, 24 vs 27 wf/s) is inside run-to-run noise. With fsync off, `steps-idem` ranged from 2% faster to 19% slower than `steps` (n=2, 4, 8). Experiment 7 repeats these measurements and gives a figure.
- **Concurrency does not help with fsync on.** At 8 clients, throughput is about the same as at 1 client (for example `steps` n=2: 116 vs 112 wf/s) and latency rises roughly 8×, because each log takes one lock per write and there is no group commit. This is a property of the prototype's store, not of the strategies.

## Experiment 5: the failure matrix with a real process and real SIGKILL

The server runs as a separate OS process with its progress log on disk (fsync on every write) and reaches the sink over a Unix socket. At the named fault point the server sends itself `SIGKILL`; the harness sees the connection drop, starts a new server process, which rebuilds its state by replaying the on-disk log, and the client retries. Source: [results/real_matrix.csv](results/real_matrix.csv), traces in `traces-real/`.

**Result: all 85 cells (5 strategies × 17 failure points) give exactly the same oracle verdict as the in-process simulation. 70 server processes were killed.** The table in experiment 1 therefore holds for real process crashes. Example trace: [traces-real/steps__after_effect_1.jsonl](traces-real/steps__after_effect_1.jsonl), which records the killed pid, its exit status (`signal: killed`) and the replacement pid.

## Experiment 6: SIGKILL from outside at arbitrary times, concurrent clients

8 concurrent clients run 480 workflows of 6 steps against one server process; each effect takes 2 ms at the sink. The harness sends `SIGKILL` to the server every 20–60 ms (seeded schedule), so one crash aborts every in-flight workflow at once and lands wherever the server happens to be. Three kill seeds per strategy. fsync is off here to keep runs short; a process kill does not lose data already written to the file, so this does not affect correctness. Source: [results/real_kill.csv](results/real_kill.csv).

| strategy | kills (3 seeds) | workflows interrupted | duplicate effects | missing effects | workflows with any violation | unrecovered |
|---|---|---|---|---|---|---|
| retry | 34 / 37 / 29 | 254 / 264 / 218 | 712 / 1036 / 609 | 0 | 221 / 240 / 204 | 0 |
| dedup | 39 / 41 / 31 | 272 / 272 / 232 | 929 / 1207 / 774 | 0 | 250 / 261 / 224 | 0 |
| steps | 30 / 31 / 26 | 232 / 238 / 200 | 221 / 243 / 199 | 0 | 220 / 236 / 191 | 0 |
| steps-commit-first | 28 / 29 / 24 | 224 / 229 / 188 | 0 | 3 / 4 / 3 | 3 / 4 / 3 | 0 |
| steps-idem | 30 / 31 / 26 | 238 / 226 / 200 | 0 | 0 | 0 | 0 |

What this adds to the earlier experiments:

- **`steps-idem` stays correct** under asynchronous kills with many in-flight workflows: 0 violations in 1,440 workflows, 664 of them interrupted.
- **With a slow effect, nearly every interruption of `steps` produces a duplicate** (220 of 232 interrupted workflows in seed 1). A kill usually arrives while the server is waiting for the sink, the sink still applies the effect, and the commit never happens. The uncertain window is as long as the effect call, not a few instructions.
- **`steps-commit-first` loses far fewer effects than `steps` duplicates** (3–4 workflows versus 191–236). Its bad window is only the gap between the commit and the request leaving for the sink; once the request is sent, the sink applies it even though the server has died. So the two orderings are not symmetric in practice: at-most-once fails rarely but silently, at-least-once fails often but visibly.
- `dedup` is no better than `retry` here; almost no kill lands after the response record is written.

**Recovery under real kills.** Source: [results/real_kill_recovery.csv](results/real_kill_recovery.csv). Recovery time is measured from the moment the restarted server is accepting requests to the completed reply, for workflows interrupted exactly once. The server restart itself (kill to accepting connections) had a median of 6.5–8.4 ms for every strategy.

| strategy | median recovery after restart, 3 seeds (ms) | extra effect attempts per interrupted workflow |
|---|---|---|
| retry | 14.7 / 14.7 / 14.7 | 2.8 / 3.9 / 2.8 |
| dedup | 14.9 / 14.9 / 15.0 | 3.4 / 4.4 / 3.3 |
| steps | 5.8 / 7.7 / 7.7 | 0.95 / 1.02 / 0.99 |
| steps-commit-first | 5.3 / 5.6 / 5.3 | 0 |
| steps-idem | 7.6 / 9.9 / 8.0 | 0.92 / 1.04 / 1.03 |

Step tracking recovers in roughly half the time of `retry` and `dedup` (5–10 ms versus about 15 ms for a 6-step, 12 ms workflow) and redoes about one effect per interrupted workflow instead of three to four. This agrees with experiment 3.

An earlier run of this experiment showed no recovery-time difference between strategies (all medians 11–15 ms). That run had two problems: another benchmark was running on the machine at the same time, and the server's log replay had a bug that made it quadratic in log size (found and fixed in experiment 8). The numbers above are from a rerun with the bug fixed and nothing else running. I did not isolate which of the two caused the earlier result.

The kill schedule is seeded, but where each kill lands depends on OS timing, so these counts are not exactly reproducible the way experiments 1, 2 and 5 are.

## Experiment 8: restart time against progress-log size

The progress log is pre-filled with synthetic records for already-completed 4-step workflows, in the store's own format. The measurement is from starting the server process to it accepting connections, median of 7 starts; after the first start one new workflow is run to check the server still works. Source: [results/restart_vs_log.csv](results/restart_vs_log.csv).

| completed workflows in the log | retry | dedup | steps |
|---|---|---|---|
| 0 | 3.9 ms | 2.7 ms | 2.9 ms |
| 1,000 | 3.1 ms | 2.8 ms (15 KB) | 3.2 ms (66 KB) |
| 10,000 | 2.8 ms | 3.8 ms (155 KB) | 7.4 ms (0.7 MB) |
| 100,000 | 3.0 ms | 13.8 ms (1.6 MB) | 48.4 ms (7.4 MB) |
| 300,000 | 2.5 ms | 43.4 ms (5.2 MB) | 156.1 ms (23 MB) |

- `retry` has nothing to replay, so its restart is a flat ~3 ms (process start).
- `dedup` and `steps` restart time grows linearly with the log: about 0.14 ms per 1,000 workflows for `dedup` and 0.5 ms per 1,000 for `steps`, which writes `n` records per workflow instead of one.
- **Durable state that is never truncated makes recovery slower over time.** The prototype has no checkpointing or log truncation, so this cost is unbounded. It is a second recovery cost of step tracking that the per-workflow measurements do not show.
- This experiment exposed a bug in my first replay code, which re-copied the remaining log for every record and so took 5.5 s for 100,000 records. It is fixed; the numbers above are after the fix.

## Experiment 7: repeated performance runs

Failure-free, 1 client, 5 repetitions per cell. Within each repetition the five strategies run back to back in rotated order, so drift in disk speed affects them alike, and each strategy's throughput is divided by that of `steps` in the same repetition. `steps-commit-first` does the same work as `steps` when nothing fails, so its ratio shows the noise floor. Values are median [min–max]. Each fsync-on run lasted 1 s and each fsync-off run 0.3 s. Full table: [results/perf_repeated.md](results/perf_repeated.md), per-run data: [results/perf_repeated.csv](results/perf_repeated.csv).

**Throughput relative to `steps` in the same repetition**

| strategy | fsync off, n=2 | fsync off, n=4 | fsync off, n=8 | fsync on, n=2 | fsync on, n=4 | fsync on, n=8 |
|---|---|---|---|---|---|---|
| retry | 1.76 [1.56–1.82] | 1.78 [1.64–1.92] | 1.87 [1.84–1.93] | 1.70 [1.39–1.89] | 2.01 [1.70–2.62] | 1.94 [1.72–2.14] |
| dedup | 1.25 [1.23–1.32] | 1.49 [1.28–1.52] | 1.66 [1.63–1.67] | 1.37 [1.20–1.58] | 1.61 [1.52–2.12] | 1.93 [1.70–1.99] |
| steps-commit-first (noise floor) | 1.00 [0.98–1.06] | 0.99 [0.97–1.07] | 1.01 [0.99–1.03] | 1.01 [0.85–1.09] | 0.94 [0.84–1.10] | 1.12 [0.85–1.28] |
| **steps-idem** | **0.97 [0.91–1.00]** | **0.94 [0.79–0.96]** | **0.95 [0.93–0.98]** | 0.93 [0.89–1.01] | 0.88 [0.77–1.06] | 1.04 [0.90–1.09] |

**Median absolute throughput (workflows/s)**

| strategy | fsync off, n=2 / 4 / 8 | fsync on, n=2 / 4 / 8 |
|---|---|---|
| retry | 315k / 166k / 88k | 250 / 134 / 60 |
| dedup | 228k / 139k / 78k | 197 / 116 / 62 |
| steps | 179k / 92k / 47k | 147 / 55 / 31 |
| steps-idem | 170k / 81k / 45k | 141 / 50 / 33 |

What this settles:

- **Without fsync, the idempotency key costs about 3–6% of throughput** relative to `steps` (median ratios 0.97, 0.94, 0.95), against a noise floor of about ±1% in the median. This is the CPU and memory cost of the key lookup and the larger sink record.
- **With fsync, the key's cost is not distinguishable from noise.** Its ratio ranges cross 1.0 at every length, and the control that does identical work varies just as much (0.85–1.28). When every durable write costs milliseconds, a few microseconds per key do not register.
- **Step tracking costs 1.7–2.0× in throughput relative to `retry`** in both modes, consistent with doubling the number of durable writes per step. `dedup` sits between and approaches `retry` as workflows get longer.
- p99 latency with fsync on: `retry` 7–25 ms, `steps` 12–40 ms, `steps-idem` 13–44 ms across the three lengths.

Five repetitions is still a small sample; the ranges above are min–max, not confidence intervals.

## The targeted improvement

**Gap chosen:** the one-step uncertain window in `steps` (effect applied, commit lost), because experiments 1 and 2 show it is the only remaining source of error once step tracking is in place.

**Improvement:** the engine attaches the stable key `<workflow ID>/<step index>` to each effect, and the sink applies an effect and records its key in one atomic operation, returning the recorded result when it sees the key again.

**What it solves, precisely:** under the crash-restart, lost-reply and repeated-request failures in the spec, replaying a step never applies its effect twice. It does this by making the effect idempotent at the sink. It does not make the effect and the progress commit atomic; they are still separate operations and the crash between them still happens, it just becomes harmless.

**What it costs:** see experiments 4 and 7. No additional progress writes, and one stored key per effect at the sink.

**What it relies on:** the sink must store keys for as long as a replay is possible, the key must be stable across restarts (it is derived from durable IDs, not generated at run time), and a step must be deterministic so that a replay sends the same effect.

## Limits of these results

- Experiments 1–4 simulate crashes in-process; experiments 5, 6 and 8 use a real server process and `SIGKILL`. Neither covers power loss or machine failure, so torn writes and lost unsynced data are out of scope.
- In the real-process runs the sink lives in the harness process, which is never killed.
- The sink and the progress store never fail. A sink that crashes between applying an effect and recording the key would reopen the window; the model assumes the sink does those two things atomically.
- Whole-process restarts with many in-flight workflows are covered only by experiment 6 (8 clients, one workload shape).
- Load is closed-loop. Request rate was not varied independently of concurrency.
- Performance numbers come from one laptop; experiment 7 repeats each cell 5 times, experiment 4 ran once.

## Suggested next steps

1. Add an open-loop load generator to sweep request rate.
2. Add checkpointing or log truncation to bound restart time (experiment 8).
3. Add group commit to the progress store and re-measure the step-tracking overhead.
4. Make the sink a separate process that can itself be killed.
5. Measure sink key-table growth over time and a key-expiry policy.
6. Repeat experiment 6 with more seeds and longer runs.
