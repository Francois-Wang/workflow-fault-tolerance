"""Figures for the capstone report. Run from report/: python3 figures/make_figures.py
Reads ../results/*.csv and writes figures/*.pdf."""
import csv
import statistics as st
from collections import defaultdict
from pathlib import Path

import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
import numpy as np
from matplotlib.colors import ListedColormap

HERE = Path(__file__).resolve().parent
RES = HERE.parent.parent / "results"

plt.rcParams.update({
    "text.usetex": True,
    "text.latex.preamble": r"\usepackage{libertine}\usepackage[libertine]{newtxmath}\usepackage[T1]{fontenc}",
    "font.family": "serif",
    "font.size": 7.5,
    "axes.labelsize": 7.5,
    "axes.titlesize": 8,
    "xtick.labelsize": 7,
    "ytick.labelsize": 7,
    "legend.fontsize": 6.8,
    "axes.linewidth": 0.6,
    "xtick.major.width": 0.6,
    "ytick.major.width": 0.6,
    "lines.linewidth": 1.1,
    "pdf.fonttype": 42,
    "savefig.bbox": "tight",
    "savefig.pad_inches": 0.02,
})
COL = 3.33  # single-column width, inches
FULL = 7.0

STRATS = ["retry", "dedup", "steps", "steps-commit-first", "steps-idem", "steps-idem-cas"]
LABEL = {s: r"\texttt{" + s + "}" for s in STRATS}
COLOR = {"retry": "#8c8c8c", "dedup": "#E69F00", "steps": "#56B4E9",
         "steps-commit-first": "#CC79A7", "steps-idem": "#009E73", "steps-idem-cas": "#0072B2"}


def rows(name):
    with open(RES / name) as f:
        return list(csv.DictReader(f))


def tt(s):
    return r"\texttt{" + s.replace("_", r"\_") + "}"


def clean(ax):
    ax.spines[["top", "right"]].set_visible(False)


# ---------------------------------------------------------------- Figure: failure-point map
def failure_map():
    m = rows("failure_matrix.csv")
    pts = list(dict.fromkeys(r["point"] for r in m))
    get = {(r["strategy"], r["point"]): (int(r["duplicate_effects"]), int(r["missing_effects"])) for r in m}
    # steps-idem-cas is not in experiment 1's file; experiment 19c ran it on the same
    # 17 points and found no violation at any of them.
    for p in pts:
        get[("steps-idem-cas", p)] = (0, 0)
    grid = np.zeros((len(pts), len(STRATS)))
    fig, ax = plt.subplots(figsize=(COL, 2.95))
    for i, p in enumerate(pts):
        for j, s in enumerate(STRATS):
            d, mi = get[(s, p)]
            grid[i, j] = d if d else (-mi if mi else 0)
    cmap = ListedColormap(["#5B8FD6", "#ffffff", "#F6C28B", "#EE8A3C", "#C9541A"])
    ax.imshow(grid, cmap=cmap, vmin=-1.5, vmax=3.5, aspect="auto")
    for i in range(len(pts)):
        for j in range(len(STRATS)):
            v = grid[i, j]
            txt = "" if v == 0 else (f"{int(v)}d" if v > 0 else f"{int(-v)}m")
            ax.text(j, i, txt, ha="center", va="center", fontsize=6.3,
                    color="white" if abs(v) >= 3 or v < 0 else "black")
    ax.set_xticks(range(len(STRATS)))
    ax.set_xticklabels([LABEL[s].replace("steps-", "steps-\n") if False else LABEL[s] for s in STRATS],
                       rotation=32, ha="right", rotation_mode="anchor")
    ax.set_yticks(range(len(pts)))
    ax.set_yticklabels([tt(p) for p in pts], fontsize=6.3)
    ax.set_xticks(np.arange(-.5, len(STRATS), 1), minor=True)
    ax.set_yticks(np.arange(-.5, len(pts), 1), minor=True)
    ax.grid(which="minor", color="#d9d9d9", linewidth=0.4)
    ax.tick_params(which="minor", length=0)
    ax.tick_params(which="major", length=2)
    for sp in ax.spines.values():
        sp.set_linewidth(0.4)
    fig.savefig(HERE / "failure_map.pdf")
    plt.close(fig)


# ---------------------------------------------------------------- Figure: key retention
def retention():
    r = rows("retention.csv")
    agg = defaultdict(lambda: defaultdict(float))
    for x in r:
        w = int(x["key_window_ticks"])
        for k in ("crash_retries", "dup_effects_from_crash_retries", "dup_effects_from_late_repeats",
                  "predicted_dup_from_crash_retries"):
            agg[w][k] += float(x[k])
        agg[w]["keys"] = max(agg[w]["keys"], float(x["max_live_keys"]))
    ws = [w for w in sorted(agg) if 0 < w < 10**12]
    fig, ax = plt.subplots(figsize=(COL, 1.75))
    xs = np.array(ws, dtype=float)
    meas = [agg[w]["dup_effects_from_crash_retries"] for w in ws]
    # predicted curve: crashes * P(delay > w) for Pareto(xm=50, alpha=1.2)
    crashes = agg[ws[0]]["crash_retries"]
    xx = np.logspace(np.log10(60), 4.3, 100)
    ax.plot(xx, crashes * (50 / xx) ** 1.2, color="#0072B2", lw=1, label=r"predicted: crashes $\times\,P(\mathrm{delay}>W)$")
    ax.plot(xs, meas, "o", color="#C9541A", ms=3.5, label="measured duplicates (crash retries)")
    ax.axhline(crashes, color="#8c8c8c", lw=0.7, ls=":")
    ax.text(70, crashes * 1.25, f"no keys: {int(crashes):,} duplicates", fontsize=6.3, color="#555555")
    ax.set_xscale("log")
    ax.set_yscale("log")
    ax.set_ylim(1, 10000)
    ax.set_xlabel(r"sink key retention window $W$ (ticks)")
    ax.set_ylabel("duplicate effects")
    ax2 = ax.twinx()
    ax2.plot(xs, [agg[w]["keys"] for w in ws], "s--", color="#009E73", ms=2.8, lw=0.8, label="keys held (right axis)")
    ax2.set_yscale("log")
    ax2.set_ylim(100, 10**5)
    ax2.set_ylabel("keys held at once", color="#009E73")
    ax2.tick_params(axis="y", colors="#009E73")
    ax.spines["top"].set_visible(False)
    ax2.spines["top"].set_visible(False)
    h1, l1 = ax.get_legend_handles_labels()
    h2, l2 = ax2.get_legend_handles_labels()
    ax.legend(h1 + h2, l1 + l2, loc="lower left", bbox_to_anchor=(0.0, 1.0), frameon=False, handlelength=1.6, ncol=1, borderaxespad=0.2)
    fig.savefig(HERE / "retention.pdf")
    plt.close(fig)


# ---------------------------------------------------------------- Figure: costs (3 panels)
def costs():
    fig, axes = plt.subplots(1, 3, figsize=(FULL, 1.85), gridspec_kw={"width_ratios": [1.15, 1.0, 1.05], "wspace": 0.36})

    # (a) relative throughput, interleaved runs, fsync on (experiment 7)
    ax = axes[0]
    q = rows("perf_repeated.csv")
    def thr(s, n):
        return [float(x["throughput_wf_per_s"]) for x in q if x["strategy"] == s and x["fsync"] == "true" and x["length"] == str(n)]
    lens = [2, 4, 8]
    show = ["dedup", "steps", "steps-commit-first", "steps-idem"]
    w = 0.19
    for k, s in enumerate(show):
        meds, lo, hi = [], [], []
        for n in lens:
            ratio = [a / b for a, b in zip(thr(s, n), thr("retry", n))]
            meds.append(st.median(ratio)); lo.append(min(ratio)); hi.append(max(ratio))
        xs = np.arange(len(lens)) + (k - 1.5) * w
        ax.bar(xs, meds, w, color=COLOR[s], label=LABEL[s], edgecolor="none")
        ax.errorbar(xs, meds, yerr=[np.array(meds) - lo, np.array(hi) - meds], fmt="none", ecolor="#333333", elinewidth=0.5, capsize=1)
    ax.axhline(1, color="#8c8c8c", lw=0.7, ls=":", label=r"\texttt{retry} $=1$")
    ax.set_xticks(range(len(lens)))
    ax.set_xticklabels([f"{n} steps" for n in lens])
    ax.set_ylim(0, 1.62)
    ax.set_yticks([0, 0.25, 0.5, 0.75, 1.0, 1.25])
    ax.set_ylabel(r"throughput relative to \texttt{retry}")
    ax.set_title(r"(a) failure-free throughput, fsync on", loc="left")
    ax.legend(frameon=False, ncol=2, loc="upper left", columnspacing=0.6, handlelength=1, borderaxespad=0.1, labelspacing=0.25)
    clean(ax)

    # (b) latency decomposition at 32 clients, group commit (experiment 13)
    ax = axes[1]
    g = rows("gc_diag.csv")
    def med(s, c, log, key):
        return st.median(float(x[key]) for x in g if x["strategy"] == s and x["clients"] == str(c) and x["log"] == log)
    names = ["retry", "dedup", "steps"]
    for j, s in enumerate(names):
        sink = med(s, 32, "sink", "records_per_wf") * med(s, 32, "sink", "mean_commit_wait_ms")
        prog = med(s, 32, "progress", "records_per_wf") * med(s, 32, "progress", "mean_commit_wait_ms")
        lat = st.median(float(x["mean_latency_ms"]) for x in g if x["strategy"] == s and x["clients"] == "32" and x["log"] == "sink")
        ax.bar(j, sink, 0.55, color="#9DB9DA", edgecolor="none", label="waiting on sink log" if j == 0 else None)
        ax.bar(j, prog, 0.55, bottom=sink, color="#33608F", edgecolor="none", label="waiting on progress log" if j == 0 else None)
        ax.plot([j - 0.33, j + 0.33], [lat, lat], color="#C9541A", lw=1.2, label="measured latency" if j == 0 else None)
        nw = int(round(med(s, 32, "sink", "records_per_wf") + med(s, 32, "progress", "records_per_wf")))
        fs = med(s, 32, "sink", "mean_fsync_ms")
        ax.text(j, lat + 2.5, f"{nw} waits\nfsync {fs:.1f} ms", ha="center", va="bottom", fontsize=6)
    ax.set_xticks(range(len(names)))
    ax.set_xticklabels([LABEL[s] for s in names])
    ax.set_ylim(0, 118)
    ax.set_yticks([0, 20, 40, 60, 80])
    ax.set_ylabel("mean latency (ms)")
    ax.set_title("(b) where latency goes, 32 clients", loc="left")
    ax.legend(frameon=False, loc="upper left", ncol=1, handlelength=1.2, borderaxespad=0.1, labelspacing=0.25)
    clean(ax)

    # (c) restart time vs log size, with and without truncation (experiments 8 and 10)
    ax = axes[2]
    rl = rows("restart_vs_log.csv")
    ck = rows("checkpoint.csv")
    for s, ls in [("steps", "-"), ("dedup", "--")]:
        d = sorted((int(x["preloaded_workflows"]), float(x["median_restart_us"]) / 1000) for x in rl if x["strategy"] == s and int(x["preloaded_workflows"]) > 0)
        ax.plot([a for a, _ in d], [b for _, b in d], ls, marker="o", ms=2.8, color=COLOR[s], label=LABEL[s] + ", no checkpoint")
        t = sorted((int(x["completed_workflows_in_log"]), float(x["median_later_restart_us"]) / 1000) for x in ck if x["strategy"] == s and x["mode"] == "checkpoint, keep last 10,000")
        ax.plot([a for a, _ in t], [b for _, b in t], ls, marker="^", ms=3, color=COLOR[s], alpha=0.55, label=LABEL[s] + ", keep last 10,000")
    r0 = sorted((int(x["preloaded_workflows"]), float(x["median_restart_us"]) / 1000) for x in rl if x["strategy"] == "retry" and int(x["preloaded_workflows"]) > 0)
    ax.plot([a for a, _ in r0], [b for _, b in r0], ":", color=COLOR["retry"], label=LABEL["retry"])
    ax.set_xscale("log")
    ax.set_yscale("log")
    ax.set_xlabel("completed workflows in the log")
    ax.set_ylabel("restart time (ms)")
    ax.set_title("(c) restart time vs.\\ log size", loc="left")
    ax.set_ylim(1.5, 900)
    ax.legend(frameon=False, loc="upper left", ncol=1, handlelength=1.8, borderaxespad=0.1, labelspacing=0.2, fontsize=6.2)
    clean(ax)
    fig.savefig(HERE / "costs.pdf")
    plt.close(fig)


if __name__ == "__main__":
    failure_map()
    retention()
    costs()
    print("wrote", ", ".join(p.name for p in sorted(HERE.glob("*.pdf"))))
