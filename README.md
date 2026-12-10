# Fault Tolerance in Stateful Workflows — prototype and fault-injection harness

A Go prototype and fault-injection harness that compares recovery mechanisms for a stateful workflow whose effects go to an external sink, kept separate from the engine's progress store. The research question: **which recovery mechanism is sufficient for a given failure, and what correctness and performance costs does it impose?**

The capstone report is [report/main.pdf](report/main.pdf) (LaTeX source in `report/`; ACM two-column format). For every experiment in detail, see [RESULTS.md](RESULTS.md).

## How it fits together

```
 client ──request(id)──▶ engine / executor ──effect(id, step, key)──▶ effect sink
   ▲   ◀──reply(value)──   │ volatile state lost on crash                │ applies "increment resource id"
   │                       ▼                                             │ records every attempt (ground truth)
   │                 progress store (durable log)                        ▼
   │                 request → response, or per-step records       sink log (durable)
   │
 oracle: reads only the sink's ground truth and the replies the client received
         → duplicate effects / missing effects / incorrect completed responses / recovered?
```

The effect and the progress commit are always two separate operations; nothing makes them atomic with each other. The fault injector crashes the executor (or the sink) at named points between those operations, or at random times.

| Strategy | What it adds |
|---|---|
| `retry` | nothing durable; the client resends |
| `dedup` | request ID → recorded response |
| `steps` | a durable record after each step's effect; resume from it |
| `steps-commit-first` | the step record before the effect (control) |
| `steps-idem` | `steps` plus a per-step idempotency key the sink honours |
| `steps-idem-cas` | `steps-idem` plus a conditional step commit (experiment 19) |

## Files

- [SPEC.md](SPEC.md) — technical specification: workflow, strategies, failure model, oracle, experiment list, simplifications.
- [RESULTS.md](RESULTS.md) — every experiment with its tables, plots and interpretation; ends with Conclusions, Limits and Future work.
- [engine.go](engine.go) — engine, progress store (with checkpointing), effect sink, fault injector, client, oracle.
- [main.go](main.go) — command dispatch and experiments 1–4 (in-process simulation).
- [proc.go](proc.go) — real-process harness: a server process killed with `SIGKILL`; experiments 5, 6 and 8.
- [perfrep.go](perfrep.go) — experiment 7, repeated performance runs.
- [sinkproc.go](sinkproc.go) — a sink that runs as its own process and can crash (experiment 9), and startup checkpointing (experiment 10).
- [load.go](load.go) — group commit (experiment 11) and the open-loop request-rate sweep (experiment 12).
- [diag.go](diag.go) — diagnostics for the group-commit gap (experiment 13) and the throughput drop past capacity (experiment 14).
- [followups.go](followups.go) — server and sink crashing together (15), sink key retention (16), checkpointing while running (17), high request rates (18).
- [overlap.go](overlap.go) — overlapping executions of the same workflow (19).
- [workloads.go](workloads.go) — four request paths taken from real applications (Rocket Rides, Temporal's money-transfer template, DeathStarBench's compose-post and hotel reservation), with step durations from the Azure Functions 2019 trace (20–22).
- [engine_test.go](engine_test.go) — tests pinning the boundary results.
- [plots.py](plots.py) — the three plots in `results/`.
- [reproduce.sh](reproduce.sh) — reruns every experiment and rewrites `results/` and `traces*/`.
- `report/` — the capstone report: `main.tex`, `refs.bib`, and `figures/make_figures.py`, which builds the three data figures from `results/`. To rebuild the PDF, run `latexmk -pdf main.tex` there, or upload `report/overleaf-upload.zip` (made by zipping those files) to Overleaf.
- `data/` — [derive_azure2019.py](data/derive_azure2019.py) turns the public Azure Functions 2019 trace into the small files in `data/azure2019/` that experiments 20–22 read (step-duration quantiles, per-minute arrivals, per-application function counts, and [a summary](data/azure2019/summary.md)). The raw trace (143 MB) is not committed; the script's header says how to download it.
- `results/` — one CSV per experiment (raw data) and a markdown table (what the program printed), plus plots.
- `traces/` — one JSONL trace per (strategy, failure point) from experiment 1; `traces-real/` — the same from real process kills (experiment 5); `traces-sink/` — the sink's log for each sink-crash run (experiment 9).

## Run

Requires Go 1.22+; the plots need Python 3 with matplotlib.

```bash
go test ./...
```

```bash
./reproduce.sh
```

`reproduce.sh` takes about 50 minutes and overwrites the committed results. To run one experiment, use `go run . <name>`, where the name is one of `matrix random recovery perf realmatrix realkill realreplay sinkcrash checkpoint perfrep groupcommit openloop gcdiag alternation overload bothcrash retention periodic highrate sustained overlap wlmatrix wlcrash wltimeout wlcost`. Groups: `all` (1–4), `real` (5, 6, 8, 9, 10), `perfrep` (7), `load` (11, 12), `diag` (13, 14), `followups` (15–19, including 18b), `workloads` (20–22).

Correctness results of experiments 1, 2, 5, 9, 16, 20a and 20b are deterministic and reproduce exactly. Experiments 6, 15, 19 and 21 depend on OS timing, and all timing numbers depend on the machine and on other activity on it.
