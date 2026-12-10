package main

import (
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

type point struct {
	name string
	step int
}

func (p point) String() string {
	if p.step < 0 {
		return p.name
	}
	return fmt.Sprintf("%s:%d", p.name, p.step)
}

// ---------------------------------------------------------------- experiment 1
// One workflow, one injected failure, every strategy x every failure point.
func matrix() {
	const n = 3
	pts := []point{{"none", -1}}
	for i := 0; i < n; i++ {
		for _, nm := range []string{"before_effect", "after_effect", "before_commit", "after_commit"} {
			pts = append(pts, point{nm, i})
		}
	}
	pts = append(pts, point{"before_complete_commit", -1}, point{"after_complete_commit", -1},
		point{"reply_lost", -1}, point{"dup_request", -1})

	csv, err := os.Create("results/failure_matrix.csv")
	must(err)
	defer csv.Close()
	fmt.Fprintln(csv, "strategy,point,duplicate_effects,missing_effects,incorrect_responses,recovered,attempts,effect_attempts")
	var md strings.Builder
	md.WriteString("Cell = duplicate effects / missing effects / incorrect completed responses. `ok` = 0/0/0. Workflow length 3.\n\n| failure point |")
	for _, s := range strategies {
		md.WriteString(" " + string(s) + " |")
	}
	md.WriteString("\n|---|")
	for range strategies {
		md.WriteString("---|")
	}
	md.WriteString("\n")
	for _, p := range pts {
		md.WriteString("| " + p.String() + " |")
		for _, st := range strategies {
			s := newSystem(st, n, "", false, 0, true)
			id := "wf-1"
			var f *Fault
			if p.name != "none" && p.name != "dup_request" {
				f = &Fault{point: p.name, step: p.step}
			}
			o := runClient(s, s.tr, id, f, p.name == "dup_request", 10)
			v := oracle(s.sink, id, n, o)
			s.tr.add("oracle", id, -1, fmt.Sprintf("duplicate=%d missing=%d incorrect_responses=%d recovered=%v", v.Dup, v.Missing, v.Incorrect, v.Recovered))
			must(s.tr.save(fmt.Sprintf("traces/%s__%s.jsonl", st, strings.ReplaceAll(p.String(), ":", "_"))))
			fmt.Fprintf(csv, "%s,%s,%d,%d,%d,%v,%d,%d\n", st, p, v.Dup, v.Missing, v.Incorrect, v.Recovered, o.Attempts, s.sink.attempts[id])
			cell := fmt.Sprintf("**%d/%d/%d**", v.Dup, v.Missing, v.Incorrect)
			if v.Dup+v.Missing+v.Incorrect == 0 {
				cell = "ok"
			}
			if !v.Recovered {
				cell += " (not recovered)"
			}
			md.WriteString(" " + cell + " |")
		}
		md.WriteString("\n")
	}
	must(os.WriteFile("results/failure_matrix.md", []byte(md.String()), 0o644))
	fmt.Print(md.String())
}

// ---------------------------------------------------------------- experiment 2
// Many workflows, random failures at every fault point, fixed seeds.
func random() {
	const n, wfs = 4, 2000
	seeds := []int64{1, 2, 3, 4, 5}
	out, err := os.Create("results/random_faults.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,p_fail,seed,workflows,duplicate_effects,missing_effects,incorrect_responses,unrecovered,wf_with_violation,total_attempts")
	fmt.Println("\nrandom faults (sum over seeds 1-5, 2000 workflows each, length 4)")
	fmt.Println("| strategy | p | duplicate effects | missing effects | incorrect responses | unrecovered | workflows with any violation |\n|---|---|---|---|---|---|---|")
	for _, p := range []float64{0.02, 0.10} {
		for _, st := range strategies {
			var td, tm, ti, tu, tv int
			for _, seed := range seeds {
				s := newSystem(st, n, "", false, 0, false)
				var d, m, ic, u, viol, att int
				for k := 0; k < wfs; k++ {
					id := fmt.Sprintf("s%d-wf%d", seed, k)
					h := fnv.New64a()
					fmt.Fprintf(h, "%d/%s", seed, id)
					rng := rand.New(rand.NewSource(int64(h.Sum64())))
					dup := rng.Float64() < p
					f := &Fault{rng: rng, p: p, max: 20}
					o := runClient(s, nil, id, f, dup, 100)
					v := oracle(s.sink, id, n, o)
					d, m, ic, att = d+v.Dup, m+v.Missing, ic+v.Incorrect, att+o.Attempts
					if !v.Recovered {
						u++
					}
					if v.Dup+v.Missing+v.Incorrect > 0 || !v.Recovered {
						viol++
					}
				}
				fmt.Fprintf(out, "%s,%.2f,%d,%d,%d,%d,%d,%d,%d,%d\n", st, p, seed, wfs, d, m, ic, u, viol, att)
				td, tm, ti, tu, tv = td+d, tm+m, ti+ic, tu+u, tv+viol
			}
			fmt.Printf("| %s | %.2f | %d | %d | %d | %d | %d / %d |\n", st, p, td, tm, ti, tu, tv, wfs*len(seeds))
		}
	}
}

func pct(d []time.Duration, q float64) float64 {
	if len(d) == 0 {
		return 0
	}
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	return float64(d[int(q*float64(len(d)-1))].Microseconds())
}

// ---------------------------------------------------------------- experiment 3
// Recovery cost: crash after the last step's effect, vary workflow length.
func recovery() {
	out, err := os.Create("results/recovery.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,length,median_recovery_us,reexecuted_effect_attempts")
	fmt.Println("\nrecovery after a crash at after_effect of the last step (sink latency 1ms, median of 15)")
	fmt.Println("| strategy | length | median recovery (us) | effect attempts beyond the required ones |\n|---|---|---|---|")
	for _, st := range strategies {
		for _, n := range []int{2, 4, 8, 16} {
			var ds []time.Duration
			extra := 0
			for r := 0; r < 15; r++ {
				s := newSystem(st, n, "", false, time.Millisecond, false)
				o := runClient(s, nil, "wf", &Fault{point: "after_effect", step: n - 1}, false, 10)
				ds = append(ds, o.Recovery)
				extra = s.sink.attempts["wf"] - n
			}
			m := pct(ds, 0.5)
			fmt.Fprintf(out, "%s,%d,%.0f,%d\n", st, n, m, extra)
			fmt.Printf("| %s | %d | %.0f | %d |\n", st, n, m, extra)
		}
	}
}

// ---------------------------------------------------------------- experiment 4
// Failure-free steady-state cost. Closed loop, real files.
func perf() {
	out, err := os.Create("results/perf.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,fsync,length,concurrency,workflows,throughput_wf_per_s,p50_us,p99_us,progress_writes_per_wf,progress_bytes_per_wf,sink_bytes_per_wf")
	fmt.Println("\nsteady state, no failures")
	fmt.Println("| strategy | fsync | length | conc | workflows run | wf/s | p50 us | p99 us | progress writes/wf | progress bytes/wf | sink bytes/wf |\n|---|---|---|---|---|---|---|---|---|---|---|")
	for _, fs := range []bool{false, true} {
		dur := 500 * time.Millisecond
		if fs {
			dur = 3 * time.Second // each fsync costs milliseconds; run longer for stable percentiles
		}
		for _, n := range []int{2, 4, 8} {
			for _, conc := range []int{1, 8} {
				for _, st := range strategies {
					dir, err := os.MkdirTemp("", "wfft")
					must(err)
					s := newSystem(st, n, dir, fs, 0, false)
					lats := make([][]time.Duration, conc)
					var wg sync.WaitGroup
					t0 := time.Now()
					deadline := t0.Add(dur)
					for w := 0; w < conc; w++ {
						wg.Add(1)
						go func(w int) {
							defer wg.Done()
							for k := 0; time.Now().Before(deadline); k++ {
								o := runClient(s, nil, fmt.Sprintf("w%d-%d", w, k), nil, false, 1)
								lats[w] = append(lats[w], o.Latency)
							}
						}(w)
					}
					wg.Wait()
					el := time.Since(t0).Seconds()
					var all []time.Duration
					for _, l := range lats {
						all = append(all, l...)
					}
					c := float64(len(all))
					row := fmt.Sprintf("%s,%v,%d,%d,%d,%.0f,%.0f,%.0f,%.2f,%.1f,%.1f", st, fs, n, conc, len(all), c/el,
						pct(all, 0.5), pct(all, 0.99), float64(s.store.wal.writes)/c, float64(s.store.wal.bytes)/c, float64(s.sink.wal.bytes)/c)
					fmt.Fprintln(out, row)
					fmt.Println("| " + strings.ReplaceAll(row, ",", " | ") + " |")
					os.RemoveAll(dir)
				}
			}
		}
	}
}

func main() {
	must(os.MkdirAll("results", 0o755))
	must(os.MkdirAll("traces", 0o755))
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		serveMain(os.Args[2:]) // real server process, started by the harness
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "sink" {
		sinkMain(os.Args[2:]) // real sink process, started by the harness
		return
	}
	which := "all"
	if len(os.Args) > 1 {
		which = os.Args[1]
	}
	if which == "all" || which == "matrix" {
		matrix()
	}
	if which == "all" || which == "random" {
		random()
	}
	if which == "all" || which == "recovery" {
		recovery()
	}
	if which == "all" || which == "perf" {
		perf()
	}
	if which == "perfrep" {
		perfrep()
	}
	if which == "real" || which == "realmatrix" {
		realMatrix()
	}
	if which == "real" || which == "realkill" {
		realKill()
	}
	if which == "real" || which == "realreplay" {
		realReplay()
	}
	if which == "real" || which == "sinkcrash" {
		sinkCrash()
	}
	if which == "real" || which == "checkpoint" {
		checkpoint()
	}
	if which == "load" || which == "groupcommit" {
		groupCommit()
	}
	if which == "load" || which == "openloop" {
		openLoop()
	}
	if which == "diag" || which == "gcdiag" {
		gcDiag()
	}
	if which == "diag" || which == "alternation" {
		fsyncAlternation()
	}
	if which == "followups" || which == "overlap" {
		overlap()
	}
	if which == "followups" || which == "bothcrash" {
		bothCrash()
	}
	if which == "followups" || which == "retention" {
		retention()
	}
	if which == "followups" || which == "periodic" {
		periodicCheckpoint()
	}
	if which == "followups" || which == "highrate" {
		highRate()
	}
	if which == "followups" || which == "sustained" {
		sustained()
	}
	if which == "diag" || which == "overload" {
		overloadDiag()
	}
	if which == "workloads" || which == "wlmatrix" {
		wlMatrix()
	}
	if which == "workloads" || which == "wlcrash" {
		wlCrash()
	}
	if which == "workloads" || which == "wltimeout" {
		wlTimeout()
	}
	if which == "workloads" || which == "wlcost" {
		wlCost()
	}
}
