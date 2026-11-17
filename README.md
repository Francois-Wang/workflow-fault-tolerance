# Fault Tolerance in Stateful Workflows — prototype and fault-injection harness

Go prototype comparing recovery mechanisms for a stateful workflow whose effects go to an external sink that is separate from the progress store.

- [SPEC.md](SPEC.md) — one-page technical specification: workflow, strategies, failure model, oracle, simplifications.
- [RESULTS.md](RESULTS.md) — what the experiments show, with tables and plots.
- [engine.go](engine.go) — engine, progress store, effect sink, fault injector, client, oracle.
- [main.go](main.go) — the four experiments.
- [engine_test.go](engine_test.go) — tests pinning the boundary results.
- `results/` — CSVs, markdown tables, plots. `traces/` — one JSONL trace per (strategy, failure point).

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

`go run . matrix | random | recovery | perf` runs one experiment. The correctness experiments are deterministic: random-fault runs use seeds 1–5 and derive each workflow's fault stream from `hash(seed, workflow ID)`. Timing numbers (recovery, perf) vary by machine.

Requires Go 1.22+; plots need Python 3 with matplotlib.
