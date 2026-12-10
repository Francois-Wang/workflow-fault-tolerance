"""Derive small, committed inputs for experiments 20-22 from the Azure
Functions 2019 trace (Shahrad et al., "Serverless in the Wild", USENIX ATC
2020; https://github.com/Azure/AzurePublicDataset).

The raw trace is not committed. To rebuild these files:

    mkdir -p data/raw && cd data/raw
    curl -LO https://github.com/Azure/AzurePublicDataset/releases/download/dataset-functions-2019/azurefunctions_dataset2019_azurefunctions-dataset2019.tar.xz
    mkdir azure2019 && bsdtar -xf azurefunctions_dataset2019_azurefunctions-dataset2019.tar.xz -C azure2019 \
        'function_durations_percentiles.anon.d*.csv' 'invocations_per_function_md.anon.d*.csv'
    cd ../.. && python3 data/derive_azure2019.py

Outputs (in data/azure2019/):
  durations_quantiles.csv  invocation-weighted execution-time quantiles (ms),
                           for orchestration-triggered functions and for all
                           functions; q = 0.000, 0.001, ..., 1.000
  orchestration_minutes.csv  invocations per minute over the 14 days, summed
                           over orchestration-triggered functions, and for the
                           busiest orchestration application alone
  orchestration_apps.csv   per application with orchestration triggers: number
                           of distinct orchestration-triggered functions and
                           their invocations over the 14 days
  summary.md               the numbers quoted in RESULTS.md

How the duration distribution is built. The trace gives, per function and
day, an execution count and seven percentiles (0, 1, 25, 50, 75, 99, 100) of
30-second-window average execution times. Each (function, day) is treated as
a piecewise-linear distribution through those points and weighted by its
count; 2,000,000 draws from the mixture (seed 1) give the quantiles. Because
the percentiles are of 30-second averages, the tails are narrower than the
true per-invocation tails.
"""

import glob
import os
import sys

import numpy as np
import pandas as pd

RAW = "data/raw/azure2019"
OUT = "data/azure2019"
KEY = ["HashOwner", "HashApp", "HashFunction"]
PCOLS = ["percentile_Average_%d" % p for p in (0, 1, 25, 50, 75, 99, 100)]
PPTS = np.array([0, 1, 25, 50, 75, 99, 100]) / 100.0


def mixture_quantiles(rows, n=2_000_000, seed=1):
    """rows: DataFrame with Count and PCOLS. Returns quantiles at 0..1 step 0.001."""
    w = rows["Count"].to_numpy(dtype=float)
    w = w / w.sum()
    pts = rows[PCOLS].to_numpy(dtype=float)
    rng = np.random.default_rng(seed)
    idx = rng.choice(len(rows), size=n, p=w)
    u = rng.random(n)
    # piecewise-linear inverse CDF through the seven percentile points
    seg = np.searchsorted(PPTS, u, side="right") - 1
    seg = np.clip(seg, 0, len(PPTS) - 2)
    lo, hi = PPTS[seg], PPTS[seg + 1]
    frac = (u - lo) / (hi - lo)
    a = pts[idx, seg]
    b = pts[idx, seg + 1]
    x = a + frac * (b - a)
    return np.quantile(x, np.linspace(0, 1, 1001))


def main():
    inv_files = sorted(glob.glob(os.path.join(RAW, "invocations_per_function_md.anon.d*.csv")))
    dur_files = sorted(glob.glob(os.path.join(RAW, "function_durations_percentiles.anon.d*.csv")))
    if len(inv_files) != 14 or len(dur_files) != 14:
        sys.exit("expected 14 invocation and 14 duration files under %s" % RAW)
    os.makedirs(OUT, exist_ok=True)

    minute_cols = [str(i) for i in range(1, 1441)]
    orch_minutes = []          # 14 x 1440 totals over orchestration functions
    per_app_minutes = {}       # app -> list of 14 arrays
    orch_dur, all_dur = [], []
    app_funcs, app_inv = {}, {}
    n_inv_total, n_inv_orch = 0, 0
    n_fn_orch, n_fn_total = set(), set()

    for day, (fi, fd) in enumerate(zip(inv_files, dur_files), start=1):
        inv = pd.read_csv(fi)
        inv["total"] = inv[minute_cols].sum(axis=1)
        n_inv_total += int(inv["total"].sum())
        n_fn_total.update(map(tuple, inv[KEY].to_numpy()))
        orch = inv[inv["Trigger"] == "orchestration"]
        n_inv_orch += int(orch["total"].sum())
        n_fn_orch.update(map(tuple, orch[KEY].to_numpy()))
        orch_minutes.append(orch[minute_cols].sum(axis=0).to_numpy())
        for app, g in orch.groupby("HashApp"):
            app_funcs.setdefault(app, set()).update(g["HashFunction"])
            app_inv[app] = app_inv.get(app, 0) + int(g["total"].sum())
            per_app_minutes.setdefault(app, [np.zeros(1440)] * 0)
        by_app = orch.groupby("HashApp")[minute_cols].sum()
        for app in by_app.index:
            lst = per_app_minutes[app]
            while len(lst) < day - 1:
                lst.append(np.zeros(1440))
            lst.append(by_app.loc[app].to_numpy())

        dur = pd.read_csv(fd)
        dur = dur[(dur["Count"] > 0)].dropna(subset=PCOLS)
        all_dur.append(dur[["Count"] + PCOLS])
        okeys = orch[KEY].drop_duplicates()
        orch_dur.append(dur.merge(okeys, on=KEY, how="inner")[["Count"] + PCOLS])
        print("day %02d: %d functions, %d orchestration, %d orchestration duration rows"
              % (day, len(inv), len(orch), len(orch_dur[-1])), flush=True)

    od = pd.concat(orch_dur, ignore_index=True)
    ad = pd.concat(all_dur, ignore_index=True)
    qo = mixture_quantiles(od)
    qa = mixture_quantiles(ad)
    pd.DataFrame({"q": np.round(np.linspace(0, 1, 1001), 3),
                  "orchestration_ms": np.round(qo, 3),
                  "all_ms": np.round(qa, 3)}).to_csv(os.path.join(OUT, "durations_quantiles.csv"), index=False)

    busiest = max(app_inv, key=app_inv.get)
    bm = per_app_minutes[busiest]
    while len(bm) < 14:
        bm.append(np.zeros(1440))
    pd.DataFrame({"minute": np.arange(14 * 1440),
                  "orchestration_invocations": np.concatenate(orch_minutes).astype(int),
                  "busiest_app_invocations": np.concatenate(bm).astype(int)}).to_csv(
        os.path.join(OUT, "orchestration_minutes.csv"), index=False)

    apps = pd.DataFrame({"app": list(app_funcs),
                         "orchestration_functions": [len(app_funcs[a]) for a in app_funcs],
                         "invocations_14d": [app_inv[a] for a in app_funcs]})
    apps["app"] = apps["app"].str[:12]  # shortened hash; enough to tell rows apart
    apps.sort_values("invocations_14d", ascending=False).to_csv(os.path.join(OUT, "orchestration_apps.csv"), index=False)

    def q(arr, p):
        return float(np.interp(p, np.linspace(0, 1, 1001), arr))

    nf = apps["orchestration_functions"]
    wf = np.repeat(nf.to_numpy(), apps["invocations_14d"].to_numpy() // 1000 + 1)
    om = np.concatenate(orch_minutes)
    bmc = np.concatenate(bm)
    with open(os.path.join(OUT, "summary.md"), "w") as f:
        f.write("# Azure Functions 2019 trace: derived numbers\n\n")
        f.write("Built by data/derive_azure2019.py from the 14 days of the trace.\n\n")
        f.write("| quantity | value |\n|---|---|\n")
        f.write("| functions (any trigger, distinct over 14 days) | %d |\n" % len(n_fn_total))
        f.write("| orchestration-triggered functions | %d |\n" % len(n_fn_orch))
        f.write("| applications with orchestration triggers | %d |\n" % len(apps))
        f.write("| invocations, all functions | %d |\n" % n_inv_total)
        f.write("| invocations, orchestration-triggered | %d (%.2f%%) |\n" % (n_inv_orch, 100.0 * n_inv_orch / n_inv_total))
        f.write("| orchestration duration rows (function-days) | %d |\n" % len(od))
        f.write("\nInvocation-weighted execution time (ms):\n\n| quantile | orchestration | all functions |\n|---|---|---|\n")
        for p in (0.1, 0.25, 0.5, 0.75, 0.9, 0.99, 0.999):
            f.write("| p%g | %.1f | %.1f |\n" % (p * 100, q(qo, p), q(qa, p)))
        f.write("\nOrchestration-triggered functions per application (apps with at least one):\n\n")
        f.write("| statistic | per application | weighted by invocations |\n|---|---|---|\n")
        for p in (0.5, 0.75, 0.9, 0.99):
            f.write("| p%g | %.0f | %.0f |\n" % (p * 100, np.quantile(nf, p), np.quantile(wf, p)))
        f.write("| max | %d | |\n" % nf.max())
        f.write("\nPer-minute orchestration invocations (all apps): mean %.0f, CV %.2f, peak/mean %.2f\n" % (om.mean(), om.std() / om.mean(), om.max() / om.mean()))
        f.write("\nBusiest orchestration app (%s..., %d functions): mean %.1f per minute, CV %.2f, peak/mean %.2f, minutes with zero %d of %d\n"
                % (busiest[:12], len(app_funcs[busiest]), bmc.mean(), bmc.std() / bmc.mean(), bmc.max() / bmc.mean(), int((bmc == 0).sum()), len(bmc)))
    print(open(os.path.join(OUT, "summary.md")).read())


if __name__ == "__main__":
    main()
