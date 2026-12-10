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
| `steps-idem-cas` (refinement, experiment 19) | same as `steps` | same as `steps-idem`, but step `i` is recorded only if exactly `i` steps are recorded; on a conflict the executor continues from the recorded progress | **yes** |

**Workflows from real applications (experiments 20–22).** Four request paths read from real code: Rocket Rides' ride request, Temporal's money-transfer template, and DeathStarBench's compose-post and hotel reservation. Their steps differ in kind: a *local* write to the application database that holds the progress record (committed in the same transaction as the step record under step tracking), an *append* (an external write that is not idempotent), an *upsert* keyed by an ID generated earlier in the workflow, a *generate* step that returns a fresh ID, and a *read*. Each external write's sink either honours idempotency keys (Stripe, bank reference IDs), cannot (an email provider), or is a database the developer runs, where a key can be added. `steps-idem-cas` uses keys only where the real sink honours them; `steps-idem-cas+app-keys` also adds them at the developer's databases; `steps-idem-cas+lock90` (experiment 21 only) also locks the workflow for 90 s of trace time per request, as Rocket Rides locks its idempotency key, and answers a concurrent request with 409 Conflict. Remote calls take times drawn from the Azure Functions 2019 trace (`data/azure2019/`). The oracle counts, per effect step, applications beyond the first (for an upsert: distinct entities beyond the first) and steps never applied.

`steps-commit-first` is a control: it shows that reordering commit and effect does not close the window, it only changes a duplicate into a missing effect.

In `steps-idem` and `steps-idem-cas` the sink checks and records the key in the same atomic operation as the effect. That atomicity is inside the sink. The effect and the engine's progress commit remain separate in every strategy.

## Failure model

**Base model (experiments 1–8, 10–14, 16–18).** Crash-stop of the executor with restart; durable state in the progress store and sink survives; no corruption, no Byzantine behaviour; the sink and the progress store do not fail; at most one executor runs a given workflow at a time.

**Extensions.** The sink also crashes and restarts (experiments 9 and 15); the server and the sink crash in the same run (experiment 15); two executors run the same workflow at once because a repeated request arrives while the first is still running (experiment 19), or because a client re-sends after a timeout while a slow workflow is still running (experiment 21). Power loss, disk corruption and network partitions are out of scope in every experiment.

Server faults are injected at named points:

| Point | Meaning |
|---|---|
| `before_effect:i`, `after_effect:i` | crash immediately before / after step `i`'s effect |
| `before_commit:i`, `after_commit:i` | crash immediately before / after step `i`'s progress commit (the points still fire in strategies with no per-step commit) |
| `before_complete_commit`, `after_complete_commit` | crash around the request-level completion record; the second is "completed, crashed before replying" |
| `reply_lost` | server finishes without crashing; the reply is dropped |
| `dup_request` | client resends the same ID after receiving a reply |

Sink fault points (experiment 9): `sink_before_apply`, `sink_between_effect_and_key` (only in a sink that writes the key as a separate record) and `sink_after_apply` (effect logged, reply not sent).

Three schedule types:

- **Deterministic**: fire once at one named point. Exactly replayable.
- **Random by point**: each point fails with probability `p`, drawn from a generator seeded by `hash(seed, workflow ID)`, so the outcome does not depend on thread interleaving. Exactly replayable.
- **Random on the workflow's timeline** (experiment 20b): one crash per workflow at a uniformly random time over its remote calls laid back to back with their trace durations; the executor crashes when the call in flight returns. Exactly replayable.
- **Random in time** (experiments 6, 15 and 19): `SIGKILL` sent at seeded random intervals, or a second executor started at a seeded random offset. The schedule is seeded, but where it lands depends on OS timing, so counts vary slightly between runs.

## Correctness oracle

The oracle reads only the sink's ground truth and the replies the client received. It never reads the progress store. Per workflow it reports separately:

- **Duplicate effects:** for each step, applications beyond the first.
- **Missing effects:** steps applied zero times.
- **Incorrect completed responses:** replies whose value is not `n`, or that claim completion while an effect is missing.
- **Recovery:** did the client eventually receive a completed reply within its retry budget.

Invariants a correct strategy must satisfy under the failure model: no duplicates, no missing effects, no incorrect responses, and recovery.

## Measurements

| Experiment | What it measures |
|---|---|
| 1 | Correctness at every named failure point, one failure per run |
| 2 | Correctness under random faults at every point, seeds 1–5 |
| 3 | Recovery time and re-executed effects after a crash at the last step |
| 4 | Failure-free throughput, p50/p99 latency, durable writes and bytes per workflow |
| 5 | Experiment 1 repeated with a real server process killed by `SIGKILL` |
| 6 | Server `SIGKILL`ed from outside at random times, concurrent clients, recovery time |
| 7 | Experiment 4 repeated 5 times with strategies interleaved |
| 8 | Server restart time against progress-log size |
| 9 | Sink process killed inside one effect |
| 10 | Checkpointing and truncation at startup; what truncation forgets |
| 11 | Group commit |
| 12 | Open-loop request-rate sweep |
| 13 | Why step tracking gains less from group commit (fsync timing, batch size, commit waits) |
| 14 | Why completions fall past capacity (admission limit, writes per second) |
| 15 | Server and sink killed at independent random times |
| 16 | Sink key retention window against retry and repeat delays (simulated) |
| 17 | Checkpointing while running |
| 18 | Open-loop rates up to 102,400 wf/s with group commit |
| 19 | Overlapping executions of the same workflow, and the conditional step commit |
| 20 | Four real workflows: every failure point (20a) and one crash at a random time on each workflow's timeline (20b) |
| 21 | Client timeouts with trace durations: how many workflows get overlapping executions, and the resulting violations |
| 22 | Failure-free latency added per workflow with trace durations, fsync on |

## Simplifications to be aware of

- The harness has two crash modes that run the same engine code. **Simulated** (experiments 1–4): the executor's stack is unwound in-process and its state discarded; the "durable" logs live in memory outside the executor, except in the performance experiment, which writes real files. One crash aborts one workflow. **Real process** (experiments 5, 6, 8, 9, 10 and 15): the server is a separate OS process with its progress log on disk, rebuilt by log replay at startup; a crash is `SIGKILL`, either self-sent at a named fault point or sent by the harness at arbitrary times, and it aborts every in-flight workflow. The sink is reached over a Unix socket; it lives in the harness process, except in experiments 9 and 15, where it is its own process with its own on-disk log.
- `SIGKILL` models a process crash, not power loss: data already written to the log file survives even without fsync.
- **Sink failures** (experiments 9 and 15): when the sink is down, the server retries an effect call until the sink answers, reusing the same idempotency key where the strategy has one. The sink acknowledges an effect only after its log record is written.
- **Checkpointing** (experiments 10 and 17): optionally, the server rewrites its progress log as one record per completed workflow plus the step records of unfinished ones (temp file, fsync, atomic rename), and can keep only the most recently completed workflows. It can do this at startup or every N commits while running; a running checkpoint waits for in-flight commits and blocks new ones until it finishes.
- **Key retention** (experiment 16): optionally, the sink forgets a key after a fixed window, measured in simulated ticks.
- **Both processes crashing** (experiment 15): the server and the sink are killed from outside at independent random times.
- **Group commit** (experiments 11–13, 17 and 18): optionally, concurrent writers to a log share one write and one fsync; each writer returns only after the fsync covering its record. Durability per record is unchanged.
- By default each durable write takes the log's lock and does its own fsync, so throughput does not scale with concurrency when fsync is on; group commit is an option.
- Load is closed-loop (fixed number of clients) except in experiments 12, 14 and 18, which use open-loop Poisson arrivals at a fixed rate, and experiment 21, where workflows arrive 1 ms apart.
- Experiments 20–22 run in one process. Experiment 21 runs at 1/20 of trace speed (durations and timeouts both scaled); experiment 22 runs in real time with each step capped at 2 s.
- Retry budgets: 10 attempts per workflow in experiments 1, 5 and 9; 100 in experiment 2; 500 in experiments 6 and 15; 20 after the overlapping attempts in experiment 19. No run exhausted its budget.
