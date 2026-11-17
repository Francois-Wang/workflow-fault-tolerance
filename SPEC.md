# Technical specification: Fault Tolerance in Stateful Workflows

## System

- **Workflow.** A logical workflow has a stable ID and a fixed sequence of `n` steps. Step `i` performs one effect: "increment resource `<workflow ID>` by one" at the effect sink. The effect is deliberately not naturally idempotent. The specified result of a workflow is: each of the `n` effects applied exactly once, final resource value `n`, and a completed response carrying value `n`.
- **Client.** Sends a request carrying the workflow ID. On an error (crash or lost reply) it resends the same ID, up to a retry budget. It may also resend the same ID after a successful reply (repeated request).
- **Server / executor.** Runs the steps. All executor state is volatile and is lost on a crash.
- **Progress store.** Durable (append-only log). Holds request-ID → response records and per-step progress records, depending on the strategy.
- **Effect sink.** A separate durable system. It records every attempted effect, how many times each `(workflow, step)` was actually applied, and the resource value. **An effect and a progress commit are always two separate operations. Nothing in the prototype makes them atomic with each other.**

## Strategies (same API, same workload, same sink semantics)

| Strategy | Durable state | On retry / restart | Sink honours idempotency keys? |
|---|---|---|---|
| `retry` | none | run all steps again | no |
| `dedup` | request ID → response, written once after the last step | return recorded response if present, else run all steps again | no |
| `steps` | one record per step, written **after** that step's effect | resume at first unrecorded step | no |
| `steps-commit-first` | one record per step, written **before** that step's effect | resume at first unrecorded step | no |
| `steps-idem` (the improvement) | same as `steps` | same as `steps`; each effect carries the key `<workflow ID>/<step>` | **yes** |

`steps-commit-first` is a control: it shows that reordering commit and effect does not close the window, it only changes a duplicate into a missing effect.

In `steps-idem` the sink checks and records the key in the same atomic operation as the effect. That atomicity is inside the sink. The effect and the engine's progress commit remain separate.

## Failure model

Crash-stop of the executor with restart; durable state in the progress store and sink survives; no corruption, no Byzantine behaviour; the sink and progress store do not fail. Faults are injected at named points:

| Point | Meaning |
|---|---|
| `before_effect:i`, `after_effect:i` | crash immediately before / after step `i`'s effect |
| `before_commit:i`, `after_commit:i` | crash immediately before / after step `i`'s progress commit (the points still fire in strategies with no per-step commit) |
| `before_complete_commit`, `after_complete_commit` | crash around the request-level completion record; the second is "completed, crashed before replying" |
| `reply_lost` | server finishes without crashing; the reply is dropped |
| `dup_request` | client resends the same ID after receiving a reply |

Two schedule types, both replayable: **deterministic** (fire once at one named point) and **random** (each point fails with probability `p`, drawn from a generator seeded by `hash(seed, workflow ID)`, so the outcome does not depend on thread interleaving).

## Correctness oracle

The oracle reads only the sink's ground truth and the replies the client received. It never reads the progress store. Per workflow it reports separately:

- **Duplicate effects:** for each step, applications beyond the first.
- **Missing effects:** steps applied zero times.
- **Incorrect completed responses:** replies whose value is not `n`, or that claim completion while an effect is missing.
- **Recovery:** did the client eventually receive a completed reply within its retry budget.

Invariants a correct strategy must satisfy under the failure model: no duplicates, no missing effects, no incorrect responses, and recovery.

## Measurements

- Correctness by failure point (experiment 1) and under random faults with seeds 1–5 (experiment 2).
- The same failure-point matrix against a real server process killed with `SIGKILL` (experiment 5), and asynchronous external kills with concurrent clients (experiment 6).
- Recovery: time from first failure to a completed reply, and effect attempts beyond the required `n` (experiment 3).
- Steady-state cost without failures: throughput, p50/p99 latency, progress-store writes and bytes per workflow, sink bytes per workflow (experiment 4), with repeated interleaved runs (experiment 7).

## Simplifications to be aware of

- The harness has two crash modes that run the same engine code. **Simulated** (experiments 1–4): the executor's stack is unwound in-process and its state discarded; the "durable" logs live in memory outside the executor, except in the performance experiment, which writes real files. One crash aborts one workflow. **Real process** (experiments 5, 6 and 8): the server is a separate OS process with its progress log on disk, rebuilt by log replay at startup; a crash is `SIGKILL`, either self-sent at a named fault point or sent by the harness at arbitrary times, and it aborts every in-flight workflow. The sink lives in the harness process and is reached over a Unix socket.
- `SIGKILL` models a process crash, not power loss: data already written to the log file survives even without fsync.
- The durable logs take one lock per write with no group commit, so throughput does not scale with concurrency when fsync is on.
- Load is closed-loop (fixed number of clients). An open-loop request-rate sweep is not implemented.
