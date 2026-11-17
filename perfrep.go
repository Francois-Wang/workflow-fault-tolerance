package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// perfOnce runs one failure-free, single-client, closed-loop measurement.
func perfOnce(st Strategy, n int, fs bool, dur time.Duration) (thr, p50, p99 float64) {
	dir, err := os.MkdirTemp("", "wfft")
	must(err)
	defer os.RemoveAll(dir)
	s := newSystem(st, n, dir, fs, 0, false)
	var lats []time.Duration
	t0 := time.Now()
	for k := 0; time.Since(t0) < dur; k++ {
		lats = append(lats, runClient(s, nil, fmt.Sprintf("w-%d", k), nil, false, 1).Latency)
	}
	el := time.Since(t0).Seconds()
	return float64(len(lats)) / el, pct(lats, 0.5), pct(lats, 0.99)
}

func med(x []float64) (m, lo, hi float64) {
	s := append([]float64(nil), x...)
	sort.Float64s(s)
	return s[len(s)/2], s[0], s[len(s)-1]
}

// perfrep repeats the failure-free measurement. Within each repetition the
// strategies run back to back, in rotated order, so slow drift in fsync cost
// hits all strategies alike and per-repetition ratios are paired.
func perfrep() {
	const reps = 5
	out, err := os.Create("results/perf_repeated.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,fsync,length,rep,throughput_wf_per_s,p50_us,p99_us")
	var md strings.Builder
	md.WriteString(fmt.Sprintf("Failure-free, 1 client, %d interleaved repetitions per cell. Values are median [min-max].\n\n", reps))
	for _, fs := range []bool{true, false} {
		dur := 300 * time.Millisecond
		if fs {
			dur = time.Second
		}
		for _, n := range []int{2, 4, 8} {
			thr := map[Strategy][]float64{}
			p99 := map[Strategy][]float64{}
			for r := 0; r < reps; r++ {
				for k := range strategies {
					st := strategies[(k+r)%len(strategies)]
					t, p50, q := perfOnce(st, n, fs, dur)
					thr[st] = append(thr[st], t)
					p99[st] = append(p99[st], q)
					fmt.Fprintf(out, "%s,%v,%d,%d,%.1f,%.0f,%.0f\n", st, fs, n, r+1, t, p50, q)
				}
			}
			md.WriteString(fmt.Sprintf("**fsync=%v, length %d**\n\n| strategy | throughput wf/s | p99 latency us | throughput relative to `%s` in the same repetition |\n|---|---|---|---|\n", fs, n, "steps"))
			for _, st := range strategies {
				m, lo, hi := med(thr[st])
				q, qlo, qhi := med(p99[st])
				var ratio []float64
				for r := 0; r < reps; r++ {
					ratio = append(ratio, thr[st][r]/thr[Steps][r])
				}
				rm, rlo, rhi := med(ratio)
				md.WriteString(fmt.Sprintf("| %s | %.0f [%.0f-%.0f] | %.0f [%.0f-%.0f] | %.2f [%.2f-%.2f] |\n", st, m, lo, hi, q, qlo, qhi, rm, rlo, rhi))
			}
			md.WriteString("\n")
		}
	}
	must(os.WriteFile("results/perf_repeated.md", []byte(md.String()), 0o644))
	fmt.Print(md.String())
}
