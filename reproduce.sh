#!/usr/bin/env bash
# Reproduce every file in results/ and traces*/.
#
# Takes about 50 minutes on an Apple silicon laptop. Close other programs
# first: the performance experiments are sensitive to other disk activity.
# Correctness results of experiments 1, 2, 5, 9, 16, 20a and 20b are deterministic and
# should match the committed files exactly; everything else depends on the
# machine and the run.
set -euo pipefail
cd "$(dirname "$0")"

go test ./...
go build -o wfft .
trap 'rm -f wfft' EXIT

run() { # run <experiment> <output .md file or ->
	echo "== $1 ($(date +%T))"
	if [ "$2" = "-" ]; then ./wfft "$1" > /dev/null; else ./wfft "$1" > "results/$2"; fi
}

# experiments 1-4: in-process simulation
run matrix      -                    # writes failure_matrix.{csv,md} and traces/
run random      random_faults.md
run recovery    recovery.md
run perf        perf.md
# experiments 5, 6, 8, 9, 10: real processes and SIGKILL
run realmatrix  real_matrix.md       # also writes traces-real/
run realkill    real_kill.md
run realreplay  restart_vs_log.md
run sinkcrash   sink_crash.md        # also writes traces-sink/
run checkpoint  checkpoint.md
# experiment 7
run perfrep     -                    # writes perf_repeated.{csv,md}
# experiments 11-12
run groupcommit group_commit.md
run openloop    open_loop.md
# experiments 13-14
run gcdiag      gc_diag.md
run alternation fsync_alternation.md
run overload    overload_diag.md
# experiments 15-19
run bothcrash   both_crash.md
run retention   retention.md
run periodic    periodic_checkpoint.md
run highrate    high_rate.md
run sustained   sustained_rate.md
run overlap     overlap.md
# experiments 20-22: real workflows with trace durations (needs data/azure2019/)
run wlmatrix    workloads_matrix.md
run wlcrash     workloads_crash.md
run wltimeout   workloads_timeout.md
run wlcost      workloads_cost.md

python3 plots.py
echo "done ($(date +%T))"
