package main

// The four follow-ups: server and sink crashing in the same run, sink key
// retention, periodic checkpointing while running, and higher request rates.

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------------------------------------------------------------- experiment 15
// Server and sink both SIGKILLed from outside, at independent random times.
func bothCrash() {
	const n, clients, perClient = 6, 8, 60
	type variant struct {
		name         string
		st           Strategy
		idem, atomic bool
	}
	vs := []variant{
		{"retry", Retry, false, true}, {"dedup", Dedup, false, true}, {"steps", Steps, false, true},
		{"steps-commit-first", CommitFirst, false, true},
		{"steps-idem, key written with effect", StepsIdem, true, true},
		{"steps-idem, key written after effect", StepsIdem, true, false},
	}
	out, err := os.Create("results/both_crash.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "variant,seed,workflows,server_kills,sink_kills,duplicate_effects,missing_effects,incorrect_responses,unrecovered,wf_with_violation")
	fmt.Printf("\nserver AND sink killed with SIGKILL at independent random times (each every 20-60 ms): %d clients, %d workflows of %d steps, 2 ms per effect; totals over seeds 1-5\n", clients, clients*perClient, n)
	fmt.Println("| variant | server kills | sink kills | duplicate effects | missing effects | incorrect responses | unrecovered | workflows with any violation |\n|---|---|---|---|---|---|---|---|")
	for _, v := range vs {
		var tk, tsk, td, tm, ti, tu, tv int
		for seed := int64(1); seed <= 5; seed++ {
			p := newProcExtSinkLat(v.st, n, v.idem, v.atomic, 2*time.Millisecond)
			p.spawn()
			stop := make(chan struct{})
			var kw sync.WaitGroup
			serverKills := 0
			killer := func(seed int64, f func()) {
				defer kw.Done()
				rng := rand.New(rand.NewSource(seed))
				for {
					select {
					case <-stop:
						return
					case <-time.After(time.Duration(20+rng.Intn(41)) * time.Millisecond):
						f()
					}
				}
			}
			kw.Add(2)
			go killer(seed, func() { p.kill(); serverKills++ })
			go killer(seed+1000, p.sup.kill)
			outs := make([][]Outcome, clients)
			var wg sync.WaitGroup
			for w := 0; w < clients; w++ {
				wg.Add(1)
				go func(w int) {
					defer wg.Done()
					for k := 0; k < perClient; k++ {
						outs[w] = append(outs[w], runClient(p, nil, fmt.Sprintf("c%d-wf%d", w, k), nil, false, 500))
					}
				}(w)
			}
			wg.Wait()
			close(stop)
			kw.Wait()
			p.sup.mu.Lock()
			sinkKills := p.sup.kills
			p.sup.mu.Unlock()
			truth := sinkFromLog(p.dir + "/sink.wal")
			var d, m, ic, u, viol int
			for w := 0; w < clients; w++ {
				for k, o := range outs[w] {
					vd := oracle(truth, fmt.Sprintf("c%d-wf%d", w, k), n, o)
					d, m, ic = d+vd.Dup, m+vd.Missing, ic+vd.Incorrect
					if !vd.Recovered {
						u++
					}
					if vd.Dup+vd.Missing+vd.Incorrect > 0 || !vd.Recovered {
						viol++
					}
				}
			}
			p.stop()
			fmt.Fprintf(out, "%q,%d,%d,%d,%d,%d,%d,%d,%d,%d\n", v.name, seed, clients*perClient, serverKills, sinkKills, d, m, ic, u, viol)
			tk, tsk, td, tm, ti, tu, tv = tk+serverKills, tsk+sinkKills, td+d, tm+m, ti+ic, tu+u, tv+viol
		}
		fmt.Printf("| %s | %d | %d | %d | %d | %d | %d | %d / %d |\n", v.name, tk, tsk, td, tm, ti, tu, tv, 5*clients*perClient)
	}
}

// ---------------------------------------------------------------- experiment 16
// Sink key retention. Simulated, deterministic. Time is counted in "ticks":
// one tick per new workflow. Some workflows crash in the uncertain window
// (after an effect, before its commit) and the client retries after a delay;
// some completed workflows are repeated by the client after a delay. Delays
// are heavy-tailed (Pareto). The engine keeps the last R completed workflows
// (as with checkpoint truncation, experiment 10); the sink keeps each key
// for W ticks.
func retention() {
	const (
		n      = 4
		N      = 20000
		R      = 1000
		pCrash = 0.05
		pRep   = 0.05
		xm     = 50.0 // Pareto scale: minimum delay, ticks
		alpha  = 1.2  // Pareto shape: smaller = heavier tail
	)
	tail := func(w float64) float64 { // P(delay > w)
		if w <= xm {
			return 1
		}
		return math.Pow(xm/w, alpha)
	}
	out, err := os.Create("results/retention.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "key_window_ticks,seed,crash_retries,late_repeats,dup_effects_from_crash_retries,dup_effects_from_late_repeats,wf_with_duplicate,max_live_keys,predicted_dup_from_crash_retries")
	fmt.Printf("\nsink key retention: %d workflows of %d steps, one per tick; %.0f%% crash in the uncertain window and retry later; %.0f%% are repeated later; delay ~ Pareto(min %.0f ticks, shape %.1f); engine keeps the last %d completed workflows. Totals over seeds 1-3.\n", N, n, pCrash*100, pRep*100, xm, alpha, R)
	fmt.Println("| sink keeps keys for (ticks) | crash retries | duplicates from crash retries (predicted) | late repeats | duplicate effects from late repeats | workflows with a duplicate | most keys held at once |\n|---|---|---|---|---|---|---|")
	type event struct {
		at     int64
		id     string
		repeat bool
	}
	windows := []int64{0, 100, 1000, 10000, math.MaxInt64}
	for _, W := range windows {
		var tc, tr, dc, dr, tw, mk int
		var pred float64
		for seed := int64(1); seed <= 3; seed++ {
			s := newSystem(StepsIdem, n, "", false, 0, false)
			var clock int64
			s.sink.clock, s.sink.keyAt = &clock, map[string]int64{}
			switch W {
			case 0:
				s.sink.idempotent = false // no keys at all: plain step tracking
			case math.MaxInt64:
			default:
				s.sink.keyTTL = W
			}
			rng := rand.New(rand.NewSource(seed))
			delay := func() int64 { return int64(xm * math.Pow(1-rng.Float64(), -1/alpha)) }
			var evs []event
			var order []string
			complete := func(id string) {
				order = append(order, id)
				if len(order) > R {
					old := order[0]
					order = order[1:]
					s.store.mu.Lock()
					delete(s.store.steps, old)
					s.store.mu.Unlock()
				}
			}
			applied := func() int {
				s.sink.mu.Lock()
				defer s.sink.mu.Unlock()
				t := 0
				for _, c := range s.sink.applied {
					t += c
				}
				return t
			}
			crashes, repeats, dupC, dupR, maxKeys := 0, 0, 0, 0, 0
			ids := map[string]bool{}
			run := func(e event) {
				before := applied()
				if _, err := s.Handle(e.id, nil); err != nil {
					panic(err)
				}
				got := applied() - before
				if e.repeat {
					dupR += got // the workflow was already complete: every effect is a duplicate
				} else {
					complete(e.id)
				}
			}
			for t := int64(0); t < N || len(evs) > 0; t++ {
				clock = t
				sort.Slice(evs, func(i, j int) bool { return evs[i].at < evs[j].at })
				for len(evs) > 0 && evs[0].at <= t {
					e := evs[0]
					evs = evs[1:]
					run(e)
				}
				if t%500 == 0 {
					if k := s.sink.sweepKeys(); k > maxKeys {
						maxKeys = k
					}
				}
				if t >= N {
					continue
				}
				id := fmt.Sprintf("wf%d", t)
				ids[id] = true
				if rng.Float64() < pCrash {
					crashes++
					f := &Fault{point: "after_effect", step: rng.Intn(n)}
					if _, err := s.Handle(id, f); err == nil {
						panic("expected crash")
					}
					evs = append(evs, event{t + delay(), id, false})
					continue
				}
				if _, err := s.Handle(id, nil); err != nil {
					panic(err)
				}
				complete(id)
				if rng.Float64() < pRep {
					repeats++
					evs = append(evs, event{t + delay(), id, true})
				}
			}
			s.sink.mu.Lock()
			total := 0
			for id := range ids {
				for i := 0; i < n; i++ {
					if s.sink.applied[id+"/"+fmt.Sprint(i)] > 1 {
						total++
						break
					}
				}
			}
			allDup := 0
			for _, c := range s.sink.applied {
				if c > 1 {
					allDup += c - 1
				}
			}
			s.sink.mu.Unlock()
			dupC = allDup - dupR
			w := float64(W)
			if W == 0 {
				w = 0
			}
			pr := float64(crashes) * tail(w)
			if W == math.MaxInt64 {
				pr = 0
			}
			fmt.Fprintf(out, "%d,%d,%d,%d,%d,%d,%d,%d,%.1f\n", W, seed, crashes, repeats, dupC, dupR, total, maxKeys, pr)
			tc, tr, dc, dr, tw = tc+crashes, tr+repeats, dc+dupC, dr+dupR, tw+total
			pred += pr
			if maxKeys > mk {
				mk = maxKeys
			}
		}
		label := fmt.Sprint(W)
		if W == 0 {
			label = "no keys"
		} else if W == math.MaxInt64 {
			label = "forever"
		}
		fmt.Printf("| %s | %d | %d (%.0f) | %d | %d | %d | %d |\n", label, tc, dc, pred, tr, dr, tw, mk)
	}
}

// ---------------------------------------------------------------- experiment 17
// Periodic checkpointing while running. The progress log starts with 100,000
// completed workflows (as in experiment 8); 32 clients run step tracking
// with group commit and fsync on.
func periodicCheckpoint() {
	const n, clients, preload, reps = 4, 32, 100000, 3
	dur := 5 * time.Second
	type mode struct {
		name   string
		every  int64
		retain int
	}
	modes := []mode{{"no checkpoint", 0, 0}, {"every 2,000 commits, keep all", 2000, 0},
		{"every 2,000 commits, keep last 10,000", 2000, 10000}, {"every 500 commits, keep last 10,000", 500, 10000}}
	var pre strings.Builder
	for w := 0; w < preload; w++ {
		for i := 0; i < n; i++ {
			fmt.Fprintf(&pre, "step pre-%d %d %d\n", w, i, i+1)
		}
	}
	out, err := os.Create("results/periodic_checkpoint.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "mode,rep,throughput_wf_per_s,p50_ms,p99_ms,max_ms,checkpoints,mean_checkpoint_ms,max_checkpoint_ms,final_log_kb,replay_ms")
	type acc struct{ thr, p50, p99, mx, ck, ckm, ckx, kb, rp []float64 }
	res := map[string]*acc{}
	for _, m := range modes {
		res[m.name] = &acc{}
	}
	for r := 0; r < reps; r++ {
		for k := range modes {
			m := modes[(k+r)%len(modes)]
			dir, err := os.MkdirTemp("", "wfck")
			must(err)
			path := dir + "/progress.wal"
			must(os.WriteFile(path, []byte(pre.String()), 0o644))
			s := newSystem(Steps, n, "", true, 0, false)
			s.sink.wal = newWAL(dir+"/sink.wal", true)
			s.store = openStore(path, true, n, false, 0)
			s.store.ckEvery, s.store.ckRetain = m.every, m.retain
			s.store.wal.group, s.sink.wal.group = true, true
			lats := make([][]time.Duration, clients)
			var wg sync.WaitGroup
			t0 := time.Now()
			for w := 0; w < clients; w++ {
				wg.Add(1)
				go func(w int) {
					defer wg.Done()
					for k := 0; time.Since(t0) < dur; k++ {
						lats[w] = append(lats[w], runClient(s, nil, fmt.Sprintf("w%d-%d", w, k), nil, false, 1).Latency)
					}
				}(w)
			}
			wg.Wait()
			el := time.Since(t0).Seconds()
			var all []time.Duration
			for _, l := range lats {
				all = append(all, l...)
			}
			fi, err := os.Stat(path)
			must(err)
			t1 := time.Now()
			re := openStore(path, false, n, false, 0)
			replay := time.Since(t1)
			re.wal.f.Close()
			s.store.wal.f.Close()
			os.RemoveAll(dir)
			sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
			mean := 0.0
			if s.store.ckCount > 0 {
				mean = float64(s.store.ckNs) / float64(s.store.ckCount) / 1e6
			}
			a := res[m.name]
			vals := []float64{float64(len(all)) / el, pct(all, 0.5) / 1000, pct(all, 0.99) / 1000, float64(all[len(all)-1].Microseconds()) / 1000,
				float64(s.store.ckCount), mean, float64(s.store.ckMaxNs) / 1e6, float64(fi.Size()) / 1024, float64(replay.Microseconds()) / 1000}
			a.thr, a.p50, a.p99, a.mx, a.ck, a.ckm, a.ckx, a.kb, a.rp = append(a.thr, vals[0]), append(a.p50, vals[1]), append(a.p99, vals[2]), append(a.mx, vals[3]), append(a.ck, vals[4]), append(a.ckm, vals[5]), append(a.ckx, vals[6]), append(a.kb, vals[7]), append(a.rp, vals[8])
			fmt.Fprintf(out, "%q,%d,%.1f,%.1f,%.1f,%.1f,%.0f,%.1f,%.1f,%.0f,%.1f\n", m.name, r+1, vals[0], vals[1], vals[2], vals[3], vals[4], vals[5], vals[6], vals[7], vals[8])
		}
	}
	fmt.Printf("\nperiodic checkpoint while running: log starts with %d completed workflows; %d clients, step tracking, %d steps, group commit, fsync on, %v per run; median of %d interleaved runs\n", preload, clients, n, dur, reps)
	fmt.Println("| mode | wf/s | p50 ms | p99 ms | max ms | checkpoints per run | mean checkpoint ms | longest checkpoint ms | log at end (KB) | replay time of final log (ms) |\n|---|---|---|---|---|---|---|---|---|---|")
	m := func(x []float64) float64 { v, _, _ := med(x); return v }
	for _, md := range modes {
		a := res[md.name]
		fmt.Printf("| %s | %.0f | %.1f | %.1f | %.0f | %.0f | %.1f | %.1f | %.0f | %.1f |\n", md.name, m(a.thr), m(a.p50), m(a.p99), m(a.mx), m(a.ck), m(a.ckm), m(a.ckx), m(a.kb), m(a.rp))
	}
}

// ---------------------------------------------------------------- experiment 18
// Higher request rates with group commit, to find where capacity runs out.
func highRate() {
	const n = 4
	out, err := os.Create("results/high_rate.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,offered_wf_per_s,seed,requests,completed_fraction,achieved_wf_per_s,p50_ms,p99_ms,longest_fsync_ms")
	fmt.Printf("\nhigh request rates, group commit, fsync on, %d steps, Poisson arrivals for 2 s + 1 s grace; median over seeds 1-3 (completed: worst seed)\n", n)
	fmt.Println("| strategy | offered wf/s | requests sent per s (median) | completed (worst seed) | completed per s within the 3 s run (median) | p50 ms | p99 ms |\n|---|---|---|---|---|---|---|")
	for _, st := range []Strategy{Retry, Steps, StepsIdem} {
		for _, rate := range []int{800, 3200, 12800, 25600, 51200, 102400} {
			var fr, q50, q99, sp, ach []float64
			for seed := int64(1); seed <= 3; seed++ {
				sent, f, a, p50, p99, ms := openLoopOnce(st, n, rate, true, seed, 2*time.Second, time.Second)
				fmt.Fprintf(out, "%s,%d,%d,%d,%.3f,%.1f,%.1f,%.1f,%.1f\n", st, rate, seed, sent, f, a, p50, p99, ms)
				fr, q50, q99, sp, ach = append(fr, f), append(q50, p50), append(q99, p99), append(sp, float64(sent)/2), append(ach, a)
			}
			_, fmin, _ := med(fr)
			a, _, _ := med(q50)
			b, _, _ := med(q99)
			s, _, _ := med(sp)
			c, _, _ := med(ach)
			fmt.Printf("| %s | %d | %.0f | %.0f%% | %.0f | %.1f | %.1f |\n", st, rate, s, fmin*100, c, a, b)
		}
	}
}

// ---------------------------------------------------------------- experiment 18b
// Sustained high rate. Experiment 18's arrivals last only 2 s, so a burst
// could finish during the drain period without the system keeping up. Here
// arrivals last 10 s; the run records completions during the arrival window,
// the drain time after arrivals stop, the number of workflows in flight
// (sampled every 50 ms), and latency for requests arriving in the first and
// the last second.
func sustained() {
	const n = 4
	window := 10 * time.Second
	strats := []Strategy{Retry, Steps, StepsIdemCAS}
	rates := []int{25600, 102400}
	out, err := os.Create("results/sustained_rate.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,offered_wf_per_s,seed,requests,sent_per_s,completed_during_arrivals_per_s,drain_ms,max_in_flight,p50_ms,p99_ms,max_ms,p99_first_second_ms,p99_last_second_ms")
	type rec struct{ at, done time.Time }
	type key struct {
		st   Strategy
		rate int
	}
	res := map[key][][]float64{}
	for seed := int64(1); seed <= 3; seed++ {
		for _, rate := range rates {
			for k := range strats {
				st := strats[(k+int(seed))%len(strats)]
				runtime.GC()
				debug.FreeOSMemory()
				dir, err := os.MkdirTemp("", "wfsus")
				must(err)
				s := newSystem(st, n, dir, true, 0, false)
				s.store.wal.group, s.sink.wal.group = true, true
				rng := rand.New(rand.NewSource(seed))
				var mu sync.Mutex
				recs := make([]rec, 0, rate*11)
				var started, finished atomic.Int64
				var maxIn atomic.Int64
				stop := make(chan struct{})
				go func() {
					for {
						select {
						case <-stop:
							return
						case <-time.After(50 * time.Millisecond):
							if v := started.Load() - finished.Load(); v > maxIn.Load() {
								maxIn.Store(v)
							}
						}
					}
				}()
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
					started.Add(1)
					wg.Add(1)
					go func(k int, at time.Time) {
						defer wg.Done()
						runClient(s, nil, fmt.Sprintf("r-%d", k), nil, false, 1)
						d := time.Now()
						finished.Add(1)
						mu.Lock()
						recs = append(recs, rec{at, d})
						mu.Unlock()
					}(sent, at)
				}
				wg.Wait()
				close(stop)
				end := t0.Add(window)
				var all, first, last []time.Duration
				during, lastDone := 0, t0
				for _, r := range recs {
					l := r.done.Sub(r.at)
					all = append(all, l)
					if r.at.Sub(t0) < time.Second {
						first = append(first, l)
					}
					if r.at.Sub(t0) >= window-time.Second {
						last = append(last, l)
					}
					if r.done.Before(end) {
						during++
					}
					if r.done.After(lastDone) {
						lastDone = r.done
					}
				}
				drain := lastDone.Sub(end)
				if drain < 0 {
					drain = 0
				}
				s.store.wal.f.Close()
				s.sink.wal.f.Close()
				os.RemoveAll(dir)
				sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
				row := []float64{float64(sent) / window.Seconds(), float64(during) / window.Seconds(), float64(drain.Milliseconds()), float64(maxIn.Load()),
					pct(all, 0.5) / 1000, pct(all, 0.99) / 1000, float64(all[len(all)-1].Microseconds()) / 1000, pct(first, 0.99) / 1000, pct(last, 0.99) / 1000}
				fmt.Fprintf(out, "%s,%d,%d,%d,%.0f,%.0f,%.0f,%.0f,%.1f,%.1f,%.1f,%.1f,%.1f\n", st, rate, seed, sent, row[0], row[1], row[2], row[3], row[4], row[5], row[6], row[7], row[8])
				res[key{st, rate}] = append(res[key{st, rate}], row)
			}
		}
	}
	fmt.Printf("\nsustained rate: group commit, fsync on, %d steps, in-process sink with no added effect delay, Poisson arrivals for %v, then wait for every request to finish; seeds 1-3, strategies interleaved, median over seeds\n", n, window)
	fmt.Println("| strategy | offered wf/s | sent per s | completed per s during arrivals | drain after arrivals stop (ms) | max in flight | p50 ms | p99 ms | max ms | p99 ms, first second | p99 ms, last second |\n|---|---|---|---|---|---|---|---|---|---|---|")
	for _, st := range strats {
		for _, rate := range rates {
			rows := res[key{st, rate}]
			m := make([]float64, len(rows[0]))
			for c := range m {
				var col []float64
				for _, r := range rows {
					col = append(col, r[c])
				}
				m[c], _, _ = med(col)
			}
			fmt.Printf("| %s | %d | %.0f | %.0f | %.0f | %.0f | %.1f | %.1f | %.1f | %.1f | %.1f |\n", st, rate, m[0], m[1], m[2], m[3], m[4], m[5], m[6], m[7], m[8])
		}
	}
}
