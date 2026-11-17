# Fault Tolerance in Stateful Workflows — prototype and fault-injection harness

Go prototype comparing recovery mechanisms for a stateful workflow whose effects go to an external sink that is separate from the progress store.

- [SPEC.md](SPEC.md) — one-page technical specification: workflow, strategies, failure model, oracle, simplifications.
- [RESULTS.md](RESULTS.md) — what the experiments show, with tables and plots; its Conclusions section answers the research question.
- [engine.go](engine.go) — engine, progress store, effect sink, fault injector, client, oracle.
- [main.go](main.go) — experiments 1–4 (in-process simulation).
- [proc.go](proc.go) — real-process harness: a server process killed with `SIGKILL`, and experiments 5, 6 and 8.
- [perfrep.go](perfrep.go) — experiment 7, repeated performance runs.
- [sinkproc.go](sinkproc.go) — a sink that runs as its own process and can crash (experiment 9), and checkpointing (experiment 10).
- [load.go](load.go) — group commit (experiment 11) and the open-loop request-rate sweep (experiment 12).
- [diag.go](diag.go) — diagnostics for the group-commit gap (experiment 13) and the throughput drop past capacity (experiment 14).
- [followups.go](followups.go) — server and sink crashing together (15), sink key retention (16), checkpointing while running (17), high request rates (18).
- [engine_test.go](engine_test.go) — tests pinning the boundary results.
- `results/` — CSVs, markdown tables, plots. `traces/` — one JSONL trace per (strategy, failure point) from the simulation; `traces-real/` — the same from real process kills; `traces-sink/` — the sink's log for each sink-crash run.

## Run

```bash
go test ./...
```

```bash
go run . all
```

```bash
python3 plots.py
```

```bash
go run . real
```

```bash
go run . perfrep
```

```bash
go run . load
```

```bash
go run . diag
```

```bash
go run . followups
```

`go run . all` runs experiments 1–4; `real` runs 5, 6, 8, 9 and 10 (starts and kills real server and sink processes); `perfrep` runs 7; `load` runs 11 and 12; `diag` runs 13 and 14; `followups` runs 15–18. `go run . matrix | random | recovery | perf | realmatrix | realkill | realreplay | sinkcrash | checkpoint | groupcommit | openloop | gcdiag | alternation | overload | bothcrash | retention | periodic | highrate` runs one experiment. The correctness experiments are deterministic: random-fault runs use seeds 1–5 and derive each workflow's fault stream from `hash(seed, workflow ID)`. Timing numbers (recovery, perf) vary by machine.

Requires Go 1.22+; plots need Python 3 with matplotlib.
