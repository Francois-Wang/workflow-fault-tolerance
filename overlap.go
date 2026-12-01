package main

// Experiment 19: overlapping executions of the same workflow.
//
// A repeated request can arrive while the first execution is still running
// (for example after a client timeout). Two executors then run the same
// workflow at once. This was not covered by experiments 1-18, where a
// repeated request always came after the first one had finished or crashed.

import (
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"sync"
	"time"
)

var overlapStrategies = []Strategy{Retry, Dedup, Steps, CommitFirst, StepsIdem, StepsIdemCAS}

// overlapOnce runs executors for one workflow at the given start offsets,
// each with its own fault plan, then (if none of them replied) retries
// sequentially until a reply arrives. It returns the oracle's verdict and
// whether the progress store recorded more steps than the workflow has.
func overlapOnce(s *Server, id string, n int, offsets []time.Duration, faults []*Fault) (Verdict, bool) {
	var mu sync.Mutex
	var o Outcome
	var wg sync.WaitGroup
	for k, d := range offsets {
		wg.Add(1)
		go func(k int, d time.Duration) {
			defer wg.Done()
			time.Sleep(d)
			r, err := s.Handle(id, faults[k])
			mu.Lock()
			o.Attempts++
			if err == nil {
				o.Replies = append(o.Replies, r)
				o.Recovered = true
			}
			mu.Unlock()
		}(k, d)
	}
	wg.Wait()
	if !o.Recovered {
		r := runClient(s, nil, id, nil, false, 20)
		o.Replies = append(o.Replies, r.Replies...)
		o.Recovered = r.Recovered
		o.Attempts += r.Attempts
	}
	return oracle(s.sink, id, n, o), len(s.store.Steps(id)) > n
}

func overlap() {
	const n = 4
	lat := 2 * time.Millisecond

	// ---- 19a: three fixed scenarios, 20 repetitions each
	type scenario struct {
		name    string
		offsets []time.Duration
		fault   func() []*Fault
	}
	none := func() []*Fault { return []*Fault{nil, nil} }
	scen := []scenario{
		{"second request 0.5 ms after the first, no crash", []time.Duration{0, 500 * time.Microsecond}, none},
		{"second request 5 ms after the first (during step 2), no crash", []time.Duration{0, 5 * time.Millisecond}, none},
		{"second request 0.5 ms after the first; both crash right after committing step 0; client retries", []time.Duration{0, 500 * time.Microsecond},
			func() []*Fault { return []*Fault{{point: "after_commit", step: 0}, {point: "after_commit", step: 0}} }},
	}
	out, err := os.Create("results/overlap_scenarios.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "scenario,strategy,repetitions,duplicate_effects,missing_effects,incorrect_responses,unrecovered,runs_with_violation,runs_with_progress_overrun")
	fmt.Printf("\noverlapping executions of one workflow (%d steps, %v per effect); 20 repetitions per cell; cell = duplicate / missing / incorrect responses, summed over repetitions\n", n, lat)
	hdr, sep := "| scenario |", "|---|"
	for _, st := range overlapStrategies {
		hdr += " " + string(st) + " |"
		sep += "---|"
	}
	fmt.Println(hdr + "\n" + sep)
	for _, sc := range scen {
		row := "| " + sc.name + " |"
		for _, st := range overlapStrategies {
			var d, m, ic, u, viol, over int
			for r := 0; r < 20; r++ {
				s := newSystem(st, n, "", false, lat, false)
				v, ov := overlapOnce(s, "wf", n, sc.offsets, sc.fault())
				d, m, ic = d+v.Dup, m+v.Missing, ic+v.Incorrect
				if !v.Recovered {
					u++
				}
				if v.Dup+v.Missing+v.Incorrect > 0 || !v.Recovered {
					viol++
				}
				if ov {
					over++
				}
			}
			fmt.Fprintf(out, "%q,%s,20,%d,%d,%d,%d,%d,%d\n", sc.name, st, d, m, ic, u, viol, over)
			cell := fmt.Sprintf("**%d/%d/%d**", d, m, ic)
			if d+m+ic == 0 {
				cell = "ok"
			}
			if u > 0 {
				cell += fmt.Sprintf(" (%d unrecovered)", u)
			}
			row += " " + cell + " |"
		}
		fmt.Println(row)
	}

	// ---- 19b: random overlaps and random crashes
	const perSeed, par = 1000, 8
	rout, err := os.Create("results/overlap_random.csv")
	must(err)
	defer rout.Close()
	fmt.Fprintln(rout, "strategy,seed,workflows,overlapping,duplicate_effects,missing_effects,incorrect_responses,unrecovered,wf_with_violation,wf_with_progress_overrun")
	fmt.Printf("\nrandom overlaps: %d workflows per seed, seeds 1-3; half get a second request at a random offset in [0, 8 ms); each executor crashes at each fault point with probability 0.1 (at most once); then the client retries until it gets a reply. Totals over seeds.\n", perSeed)
	fmt.Println("| strategy | workflows | overlapping | duplicate effects | missing effects | incorrect responses | unrecovered | workflows with any violation | workflows whose progress record overran |\n|---|---|---|---|---|---|---|---|---|")
	for _, st := range overlapStrategies {
		var tw, to, td, tm, ti, tu, tv, tov int
		for seed := int64(1); seed <= 3; seed++ {
			s := newSystem(st, n, "", false, lat, false)
			type res struct {
				v    Verdict
				ov   bool
				over bool
			}
			results := make([]res, perSeed)
			jobs := make(chan int)
			var wg sync.WaitGroup
			for w := 0; w < par; w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for k := range jobs {
						id := fmt.Sprintf("s%d-wf%d", seed, k)
						h := fnv.New64a()
						fmt.Fprintf(h, "%d/%s", seed, id)
						rng := rand.New(rand.NewSource(int64(h.Sum64())))
						offs := []time.Duration{0}
						overlapping := rng.Float64() < 0.5
						if overlapping {
							offs = append(offs, time.Duration(rng.Int63n(int64(8*time.Millisecond))))
						}
						fs := make([]*Fault, len(offs))
						for i := range fs {
							fs[i] = &Fault{rng: rand.New(rand.NewSource(rng.Int63())), p: 0.1, max: 1}
						}
						v, ov := overlapOnce(s, id, n, offs, fs)
						results[k] = res{v, overlapping, ov}
					}
				}()
			}
			for k := 0; k < perSeed; k++ {
				jobs <- k
			}
			close(jobs)
			wg.Wait()
			var ow, d, m, ic, u, viol, over int
			for _, r := range results {
				if r.ov {
					ow++
				}
				d, m, ic = d+r.v.Dup, m+r.v.Missing, ic+r.v.Incorrect
				if !r.v.Recovered {
					u++
				}
				if r.v.Dup+r.v.Missing+r.v.Incorrect > 0 || !r.v.Recovered {
					viol++
				}
				if r.over {
					over++
				}
			}
			fmt.Fprintf(rout, "%s,%d,%d,%d,%d,%d,%d,%d,%d,%d\n", st, seed, perSeed, ow, d, m, ic, u, viol, over)
			tw, to, td, tm, ti, tu, tv, tov = tw+perSeed, to+ow, td+d, tm+m, ti+ic, tu+u, tv+viol, tov+over
		}
		fmt.Printf("| %s | %d | %d | %d | %d | %d | %d | %d | %d |\n", st, tw, to, td, tm, ti, tu, tv, tov)
	}

	// ---- 19c: the conditional commit changes nothing for a single executor
	bad := 0
	for _, p := range matrixPoints(3) {
		s := newSystem(StepsIdemCAS, 3, "", false, 0, false)
		var f *Fault
		if p.name != "none" && p.name != "dup_request" {
			f = &Fault{point: p.name, step: p.step}
		}
		v := oracle(s.sink, "wf", 3, runClient(s, nil, "wf", f, p.name == "dup_request", 10))
		if v.Dup+v.Missing+v.Incorrect > 0 || !v.Recovered {
			bad++
		}
	}
	fmt.Printf("\nsteps-idem-cas on the experiment 1 failure matrix (one executor, %d failure points): %d points with a violation\n", len(matrixPoints(3)), bad)
}

// matrixPoints is the experiment 1 list of failure points for n steps.
func matrixPoints(n int) []point {
	pts := []point{{"none", -1}}
	for i := 0; i < n; i++ {
		for _, nm := range []string{"before_effect", "after_effect", "before_commit", "after_commit"} {
			pts = append(pts, point{nm, i})
		}
	}
	return append(pts, point{"before_complete_commit", -1}, point{"after_complete_commit", -1},
		point{"reply_lost", -1}, point{"dup_request", -1})
}
