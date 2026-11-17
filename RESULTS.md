# Results: which recovery mechanism is sufficient for which failure?

All numbers below were produced by `go run . all` on 2026-11-16 (Go 1.26.2, Apple silicon Mac, 11 cores). Definitions are in [SPEC.md](SPEC.md). Correctness numbers are deterministic; timing numbers are from one run on one machine.

## Summary

| Mechanism | Sufficient for | Not sufficient for | Failure-free cost per workflow of `n` steps |
|---|---|---|---|
| `retry` | a crash before the first effect | every failure after the first effect, including a lost reply and a repeated request | 0 progress writes |
| `dedup` | lost reply, repeated request, crash after the response record is saved | any crash between the first effect and the response record: the whole workflow reruns | 1 progress write |
| `steps` | everything above, plus any crash that falls after a step's commit and before the next effect | a crash between a step's effect and its commit: that one effect is applied twice | `n` progress writes |
| `steps-commit-first` (control) | — | a crash between a step's commit and its effect: that effect never happens, and the workflow still reports completion | `n` progress writes |
| `steps-idem` (improvement) | every injected failure in the model | — (within this failure model) | `n` progress writes, plus one stored key per effect at the sink |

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
- `steps` and `steps-commit-first` have the same number of affected workflows. The two orderings have windows of the same size; they differ only in which kind of error results.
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
- **The time overhead of `steps-idem` over `steps` is not resolved by these runs.** With fsync on, `steps` and `steps-commit-first` do identical work yet differ by up to 25% (56 vs 42 wf/s at n=4), so the fsync-on gap between `steps` and `steps-idem` (102 vs 112, 43 vs 56, 24 vs 27 wf/s) is inside run-to-run noise. With fsync off, `steps-idem` ranged from 2% faster to 19% slower than `steps` (n=2, 4, 8). Repeated runs are needed before quoting a figure.
- **Concurrency does not help with fsync on.** At 8 clients, throughput is about the same as at 1 client (for example `steps` n=2: 116 vs 112 wf/s) and latency rises roughly 8×, because each log takes one lock per write and there is no group commit. This is a property of the prototype's store, not of the strategies.

## The targeted improvement

**Gap chosen:** the one-step uncertain window in `steps` (effect applied, commit lost), because experiments 1 and 2 show it is the only remaining source of error once step tracking is in place.

**Improvement:** the engine attaches the stable key `<workflow ID>/<step index>` to each effect, and the sink applies an effect and records its key in one atomic operation, returning the recorded result when it sees the key again.

**What it solves, precisely:** under the crash-restart, lost-reply and repeated-request failures in the spec, replaying a step never applies its effect twice. It does this by making the effect idempotent at the sink. It does not make the effect and the progress commit atomic; they are still separate operations and the crash between them still happens, it just becomes harmless.

**What it costs:** see the performance section. No additional progress writes, and one stored key per effect at the sink.

**What it relies on:** the sink must store keys for as long as a replay is possible, the key must be stable across restarts (it is derived from durable IDs, not generated at run time), and a step must be deterministic so that a replay sends the same effect.

## Limits of these results

- Crashes are simulated in-process, not by killing an OS process, and the correctness runs keep the durable logs in memory outside the executor. Torn writes and partial fsyncs are out of scope.
- The sink and the progress store never fail. A sink that crashes between applying an effect and recording the key would reopen the window; the model assumes the sink does those two things atomically.
- One executor crashes at a time. Whole-process restarts with many in-flight workflows are not modelled.
- Load is closed-loop. Request rate was not varied independently of concurrency.
- Performance numbers come from one run on one laptop.

## Suggested next steps

1. Replace the in-process crash with a real child process killed by `SIGKILL`, with both logs on disk, and confirm the failure matrix is unchanged.
2. Add an open-loop load generator to sweep request rate.
3. Add group commit to the progress store and re-measure the step-tracking overhead.
4. Measure sink key-table growth over time and a key-expiry policy.
