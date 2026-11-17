package main

// Diagnostics for two results the earlier experiments left unexplained.

import (
	"fmt"
	"math/rand"
	"os"
	"sync"
	"time"
)

// ---------------------------------------------------------------- experiment 13
// Why does step tracking gain less from group commit than retry?
func gcDiag() {
	const n, reps = 4, 5
	out, err := os.Create("results/gc_diag.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,clients,rep,throughput_wf_per_s,mean_latency_ms,log,records_per_wf,fsyncs_per_wf,records_per_fsync,mean_fsync_ms,mean_commit_wait_ms")
	fmt.Printf("\nwhere a workflow's time goes under group commit (fsync on, %d steps, closed loop, 1 s per run, %d repetitions with strategies interleaved, medians shown)\n", n, reps)
	fmt.Println("| strategy | clients | wf/s | mean latency ms | sink: records/wf | sink: records per fsync | sink: mean fsync ms | sink: mean wait per record ms | progress: records/wf | progress: records per fsync | progress: mean fsync ms | progress: mean wait per record ms | latency predicted from waits, ms |\n|---|---|---|---|---|---|---|---|---|---|---|---|---|")
	type logm struct{ rpw, rpf, fs, wait []float64 }
	type cell struct {
		thr, lat []float64
		lm       [2]logm
	}
	sts := []Strategy{Retry, Dedup, Steps}
	for _, conc := range []int{1, 32} {
		cells := map[Strategy]*cell{}
		for _, st := range sts {
			cells[st] = &cell{}
		}
		for r := 0; r < reps; r++ {
			for k := range sts {
				st := sts[(k+r)%len(sts)]
				cl := cells[st]
				dir, err := os.MkdirTemp("", "wfft")
				must(err)
				s := newSystem(st, n, dir, true, 0, false)
				s.store.wal.group, s.sink.wal.group = true, true
				var mu sync.Mutex
				var sum time.Duration
				cnt := 0
				var wg sync.WaitGroup
				t0 := time.Now()
				for w := 0; w < conc; w++ {
					wg.Add(1)
					go func(w int) {
						defer wg.Done()
						for k := 0; time.Since(t0) < time.Second; k++ {
							l := runClient(s, nil, fmt.Sprintf("w%d-%d", w, k), nil, false, 1).Latency
							mu.Lock()
							sum += l
							cnt++
							mu.Unlock()
						}
					}(w)
				}
				wg.Wait()
				el := time.Since(t0).Seconds()
				c := float64(cnt)
				cl.thr = append(cl.thr, c/el)
				cl.lat = append(cl.lat, sum.Seconds()*1000/c)
				for i, wl := range []*WAL{s.sink.wal, s.store.wal} {
					wr, fs := wl.counts()
					rpw, rpf, mfs, mw := float64(wr)/c, 0.0, 0.0, 0.0
					if fs > 0 {
						rpf = float64(wr) / float64(fs)
						mfs = float64(wl.syncNs.Load()) / float64(fs) / 1e6
					}
					if wr > 0 {
						mw = float64(wl.waitNs.Load()) / float64(wr) / 1e6
					}
					lm := &cl.lm[i]
					lm.rpw, lm.rpf, lm.fs, lm.wait = append(lm.rpw, rpw), append(lm.rpf, rpf), append(lm.fs, mfs), append(lm.wait, mw)
					fmt.Fprintf(out, "%s,%d,%d,%.1f,%.2f,%s,%.2f,%.3f,%.2f,%.2f,%.2f\n", st, conc, r+1, c/el, sum.Seconds()*1000/c, []string{"sink", "progress"}[i], rpw, float64(fs)/c, rpf, mfs, mw)
				}
				os.RemoveAll(dir)
			}
		}
		m := func(x []float64) float64 { v, _, _ := med(x); return v }
		for _, st := range sts {
			cl := cells[st]
			lm := cl.lm
			pred := m(lm[0].rpw)*m(lm[0].wait) + m(lm[1].rpw)*m(lm[1].wait)
			fmt.Printf("| %s | %d | %.0f | %.1f | %.0f | %.1f | %.2f | %.2f | %.0f | %.1f | %.2f | %.2f | %.1f |\n", st, conc, m(cl.thr), m(cl.lat),
				m(lm[0].rpw), m(lm[0].rpf), m(lm[0].fs), m(lm[0].wait), m(lm[1].rpw), m(lm[1].rpf), m(lm[1].fs), m(lm[1].wait), pred)
		}
	}

	// Does an fsync on one file slow down an fsync on another file?
	fo, err := os.Create("results/fsync_interference.csv")
	must(err)
	defer fo.Close()
	fmt.Fprintln(fo, "files_fsyncing_concurrently,rep,mean_fsync_ms,fsyncs_per_s_total")
	fmt.Println("\nfsync interference: each file gets a 40-byte write then fsync, in a tight loop, for 2 s")
	fmt.Println("| files fsyncing at the same time | mean fsync ms (median of 3) | total fsyncs per second (median of 3) |\n|---|---|---|")
	for _, k := range []int{1, 2, 4} {
		var ms, tot []float64
		for r := 0; r < 3; r++ {
			dir, err := os.MkdirTemp("", "fsi")
			must(err)
			var wg sync.WaitGroup
			var mu sync.Mutex
			var dsum time.Duration
			cnt := 0
			t0 := time.Now()
			for i := 0; i < k; i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					f, err := os.Create(fmt.Sprintf("%s/f%d", dir, i))
					must(err)
					defer f.Close()
					for time.Since(t0) < 2*time.Second {
						f.WriteString("0123456789012345678901234567890123456789")
						t := time.Now()
						f.Sync()
						d := time.Since(t)
						mu.Lock()
						dsum += d
						cnt++
						mu.Unlock()
					}
				}(i)
			}
			wg.Wait()
			el := time.Since(t0).Seconds()
			os.RemoveAll(dir)
			m, t := dsum.Seconds()*1000/float64(cnt), float64(cnt)/el
			ms, tot = append(ms, m), append(tot, t)
			fmt.Fprintf(fo, "%d,%d,%.2f,%.1f\n", k, r+1, m, t)
		}
		a, _, _ := med(ms)
		b, _, _ := med(tot)
		fmt.Printf("| %d | %.2f | %.0f |\n", k, a, b)
	}
}

// One writer, fsyncing either one file or two files in alternation.
func fsyncAlternation() {
	fo, err := os.Create("results/fsync_alternation.csv")
	must(err)
	defer fo.Close()
	fmt.Fprintln(fo, "pattern,rep,mean_fsync_ms,fsyncs_per_s")
	fmt.Println("\nfsync alternation: ONE writer, 40-byte write then fsync, for 2 s, runs interleaved")
	fmt.Println("| pattern | mean fsync ms (median of 5) [min-max] |\n|---|---|")
	res := map[int][]float64{}
	for r := 0; r < 5; r++ {
		for _, files := range []int{1, 2} {
			dir, err := os.MkdirTemp("", "fsa")
			must(err)
			fs := make([]*os.File, files)
			for i := range fs {
				fs[i], err = os.Create(fmt.Sprintf("%s/f%d", dir, i))
				must(err)
			}
			var dsum time.Duration
			cnt := 0
			t0 := time.Now()
			for k := 0; time.Since(t0) < 2*time.Second; k++ {
				f := fs[k%files]
				f.WriteString("0123456789012345678901234567890123456789")
				t := time.Now()
				f.Sync()
				dsum += time.Since(t)
				cnt++
			}
			el := time.Since(t0).Seconds()
			for _, f := range fs {
				f.Close()
			}
			os.RemoveAll(dir)
			m := dsum.Seconds() * 1000 / float64(cnt)
			res[files] = append(res[files], m)
			fmt.Fprintf(fo, "%d_files,%d,%.2f,%.1f\n", files, r+1, m, float64(cnt)/el)
		}
	}
	for _, files := range []int{1, 2} {
		m, lo, hi := med(res[files])
		name := "same file every time"
		if files == 2 {
			name = "alternate between two files"
		}
		fmt.Printf("| %s | %.2f [%.2f-%.2f] |\n", name, m, lo, hi)
	}
}

// ---------------------------------------------------------------- experiment 14
// Why do completions fall when the offered rate goes past capacity?
// Same open-loop workload as experiment 12 (one fsync per write), with and
// without an admission limit, counting all durable writes, not only
// finished workflows.
func overloadDiag() {
	const n, limit = 4, 4
	window, grace := 2*time.Second, time.Second
	out, err := os.Create("results/overload_diag.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,admission_limit,offered_wf_per_s,seed,requests,completed,completed_per_s,durable_writes_per_s,writes_per_completed_wf,in_flight_at_end,p50_ms_completed")
	fmt.Printf("\noverload: fsync on, one fsync per write, %d steps, Poisson arrivals for %v + %v grace; median over seeds 1-3\n", n, window, grace)
	fmt.Println("| strategy | admission | offered wf/s | completed per s | durable writes per s (all logs) | writes per completed workflow | workflows started but unfinished at end | p50 ms of completed |\n|---|---|---|---|---|---|---|---|")
	for _, st := range []Strategy{Retry, Steps} {
		for _, lim := range []int{0, limit} {
			for _, rate := range []int{25, 50, 100, 200, 400, 800} {
				var cps, wps, wpc, unf, p50s []float64
				for _, seed := range []int64{1, 2, 3} {
					dir, err := os.MkdirTemp("", "wfft")
					must(err)
					s := newSystem(st, n, dir, true, 0, false)
					var sem chan struct{}
					if lim > 0 {
						sem = make(chan struct{}, lim)
					}
					rng := rand.New(rand.NewSource(seed))
					var mu sync.Mutex
					var lats []time.Duration
					started := 0
					var wg sync.WaitGroup
					t0 := time.Now()
					at, sent := t0, 0
					for {
						at = at.Add(time.Duration(rng.ExpFloat64() / float64(rate) * float64(time.Second)))
						if at.Sub(t0) > window {
							break
						}
						time.Sleep(time.Until(at))
						sent++
						wg.Add(1)
						go func(k int, at time.Time) {
							defer wg.Done()
							if sem != nil {
								sem <- struct{}{}
								defer func() { <-sem }()
							}
							mu.Lock()
							started++
							mu.Unlock()
							runClient(s, nil, fmt.Sprintf("r-%d", k), nil, false, 1)
							d := time.Since(at)
							mu.Lock()
							lats = append(lats, d)
							mu.Unlock()
						}(sent, at)
					}
					time.Sleep(grace)
					mu.Lock()
					done, st0 := append([]time.Duration(nil), lats...), started
					mu.Unlock()
					w1, _ := s.store.wal.counts()
					w2, _ := s.sink.wal.counts()
					el := time.Since(t0).Seconds()
					s.store.wal.closed.Store(true)
					s.sink.wal.closed.Store(true)
					wg.Wait()
					os.RemoveAll(dir)
					c := float64(len(done))
					wr := float64(w1 + w2)
					per := 0.0
					if c > 0 {
						per = wr / c
					}
					cps, wps, wpc, unf, p50s = append(cps, c/el), append(wps, wr/el), append(wpc, per), append(unf, float64(st0-len(done))), append(p50s, pct(done, 0.5)/1000)
					fmt.Fprintf(out, "%s,%d,%d,%d,%d,%d,%.1f,%.1f,%.2f,%d,%.1f\n", st, lim, rate, seed, sent, len(done), c/el, wr/el, per, st0-len(done), pct(done, 0.5)/1000)
				}
				m := func(x []float64) float64 { v, _, _ := med(x); return v }
				adm := "none"
				if lim > 0 {
					adm = fmt.Sprintf("at most %d workflows in progress", lim)
				}
				fmt.Printf("| %s | %s | %d | %.0f | %.0f | %.1f | %.0f | %.0f |\n", st, adm, rate, m(cps), m(wps), m(wpc), m(unf), m(p50s))
			}
		}
	}
}
