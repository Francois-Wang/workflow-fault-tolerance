"""Plots for the capstone results. Usage: python3 plots.py  (reads results/*.csv, writes results/*.png)"""
import csv
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
import numpy as np

STRATS = ["retry", "dedup", "steps", "steps-commit-first", "steps-idem"]
COL = dict(zip(STRATS, ["#4C72B0", "#DD8452", "#55A868", "#937860", "#8172B3"]))


def rows(name):
    with open(f"results/{name}.csv") as f:
        return list(csv.DictReader(f))


# 1. failure-point matrix: duplicates and missing effects per (point, strategy)
m = rows("failure_matrix")
pts = list(dict.fromkeys(r["point"] for r in m))
fig, axes = plt.subplots(1, 2, figsize=(11, 6.5), sharey=True)
for ax, key, title, cmap in [(axes[0], "duplicate_effects", "Duplicate effects", "Oranges"),
                             (axes[1], "missing_effects", "Missing effects", "Purples")]:
    g = np.array([[int(next(r[key] for r in m if r["point"] == p and r["strategy"] == s)) for s in STRATS] for p in pts])
    ax.imshow(g, cmap=cmap, vmin=0, vmax=3, aspect="auto")
    for i in range(len(pts)):
        for j in range(len(STRATS)):
            ax.text(j, i, g[i, j], ha="center", va="center", color="white" if g[i, j] >= 2 else "black", fontsize=9)
    ax.set_xticks(range(len(STRATS)), STRATS, rotation=30, ha="right")
    ax.set_yticks(range(len(pts)), pts)
    ax.set_title(title)
fig.suptitle("One injected failure per run, workflow length 3 (0 = correct)")
fig.tight_layout()
fig.savefig("results/failure_matrix.png", dpi=150)

# 2. recovery time vs workflow length
r = rows("recovery")
fig, ax = plt.subplots(figsize=(6.5, 4))
for s in STRATS:
    d = [x for x in r if x["strategy"] == s]
    ax.plot([int(x["length"]) for x in d], [float(x["median_recovery_us"]) / 1000 for x in d], marker="o", color=COL[s], label=s)
ax.set_xlabel("workflow length (steps)")
ax.set_ylabel("median recovery time (ms)")
ax.set_title("Recovery after a crash at the last step (1 ms per effect)")
ax.set_xticks([2, 4, 8, 16])
ax.legend(frameon=False)
ax.spines[["top", "right"]].set_visible(False)
fig.tight_layout()
fig.savefig("results/recovery.png", dpi=150)

# 3. steady-state throughput and p99 with fsync on, concurrency 1
p = [x for x in rows("perf") if x["fsync"] == "true" and x["concurrency"] == "1"]
lens = sorted({int(x["length"]) for x in p})
fig, axes = plt.subplots(1, 2, figsize=(11, 4))
w = 0.16
for k, s in enumerate(STRATS):
    d = {int(x["length"]): x for x in p if x["strategy"] == s}
    xs = np.arange(len(lens)) + (k - 2) * w
    axes[0].bar(xs, [float(d[l]["throughput_wf_per_s"]) for l in lens], w, color=COL[s], label=s)
    axes[1].bar(xs, [float(d[l]["p99_us"]) / 1000 for l in lens], w, color=COL[s], label=s)
for ax, yl in zip(axes, ["throughput (workflows/s)", "p99 latency (ms)"]):
    ax.set_xticks(range(len(lens)), [f"length {l}" for l in lens])
    ax.set_ylabel(yl)
    ax.spines[["top", "right"]].set_visible(False)
axes[0].legend(frameon=False)
fig.suptitle("Failure-free cost, fsync on every durable write, 1 client")
fig.tight_layout()
fig.savefig("results/perf.png", dpi=150)
print("wrote results/failure_matrix.png, recovery.png, perf.png")
