package main

// Group commit (closed loop) and request-rate sweep (open loop).

import (
	"fmt"
	"math/rand"
	"os"
	"sync"
	"time"
)

var loadStrategies = []Strategy{Retry, Dedup, Steps, StepsIdem}

// closedLoop runs conc clients back to back for dur with fsync on.
func closedLoop(st Strategy, n, conc int, group bool, dur time.Duration) (thr, p50, p99, fsyncsPerWf float64) {
	dir, err := os.MkdirTemp("", "wfft")
	must(err)
	defer os.RemoveAll(dir)
	s := newSystem(st, n, dir, true, 0, false)
	s.store.wal.group, s.sink.wal.group = group, group
	lats := make([][]time.Duration, conc)
	var wg sync.WaitGroup
	t0 := time.Now()
	for w := 0; w < conc; w++ {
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
	c := float64(len(all))
	return c / el, pct(all, 0.5), pct(all, 0.99), float64(s.store.wal.fsyncs+s.sink.wal.fsyncs) / c
}

// ---------------------------------------------------------------- experiment 11
func groupCommit() {
	const n, reps = 4, 3
	out, err := os.Create("results/group_commit.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,clients,group_commit,rep,throughput_wf_per_s,p50_us,p99_us,fsyncs_per_wf")
	fmt.Printf("\ngroup commit: fsync on, %d steps, closed loop, median of %d one-second runs\n", n, reps)
	fmt.Println("| strategy | clients | throughput wf/s, one fsync per write | throughput wf/s, group commit | speed-up | p99 ms, per write | p99 ms, group | fsyncs per workflow, per write | fsyncs per workflow, group |\n|---|---|---|---|---|---|---|---|---|")
	for _, conc := range []int{1, 8, 32} {
		for _, st := range loadStrategies {
			var thr, p99, fs [2][]float64
			for r := 0; r < reps; r++ {
				for g := 0; g < 2; g++ {
					t, p50, q, f := closedLoop(st, n, conc, g == 1, time.Second)
					thr[g], p99[g], fs[g] = append(thr[g], t), append(p99[g], q), append(fs[g], f)
					fmt.Fprintf(out, "%s,%d,%v,%d,%.1f,%.0f,%.0f,%.2f\n", st, conc, g == 1, r+1, t, p50, q, f)
				}
			}
			t0, _, _ := med(thr[0])
			t1, _, _ := med(thr[1])
			q0, _, _ := med(p99[0])
			q1, _, _ := med(p99[1])
			f0, _, _ := med(fs[0])
			f1, _, _ := med(fs[1])
			fmt.Printf("| %s | %d | %.0f | %.0f | %.1fx | %.0f | %.0f | %.1f | %.1f |\n", st, conc, t0, t1, t1/t0, q0/1000, q1/1000, f0, f1)
		}
	}
}

// ---------------------------------------------------------------- experiment 12
// Open loop: requests arrive at a fixed average rate (Poisson, seeded)
// whether or not earlier ones have finished. Latency is measured from each
// request's scheduled arrival time, so queueing delay is included.
func openLoopOnce(st Strategy, n, rate int, group bool, seed int64, window, grace time.Duration) (sent int, frac, achieved, p50, p99, maxSyncMs float64) {
	dir, err := os.MkdirTemp("", "wfft")
	must(err)
	s := newSystem(st, n, dir, true, 0, false)
	s.store.wal.group, s.sink.wal.group = group, group
	rng := rand.New(rand.NewSource(seed))
	var mu sync.Mutex
	var lats []time.Duration
	var wg sync.WaitGroup
	t0 := time.Now()
	at := t0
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
			runClient(s, nil, fmt.Sprintf("r-%d", k), nil, false, 1)
			d := time.Since(at)
			mu.Lock()
			lats = append(lats, d)
			mu.Unlock()
		}(sent, at)
	}
	time.Sleep(grace)
	mu.Lock()
	done := append([]time.Duration(nil), lats...)
	mu.Unlock()
	el := time.Since(t0).Seconds()
	ms := s.store.wal.maxSync.Load()
	if m := s.sink.wal.maxSync.Load(); m > ms {
		ms = m
	}
	// let anything still queued drain without touching the disk
	s.store.wal.closed.Store(true)
	s.sink.wal.closed.Store(true)
	wg.Wait()
	os.RemoveAll(dir)
	return sent, float64(len(done)) / float64(sent), float64(len(done)) / el, pct(done, 0.5) / 1000, pct(done, 0.99) / 1000, float64(ms) / 1e6
}

func openLoop() {
	const n = 4
	seeds := []int64{1, 2, 3}
	rates := []int{25, 50, 100, 200, 400, 800}
	window, grace := 2*time.Second, time.Second
	out, err := os.Create("results/open_loop.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,group_commit,offered_wf_per_s,seed,requests,completed_fraction,achieved_wf_per_s,p50_ms,p99_ms,longest_fsync_ms")
	fmt.Printf("\nopen loop: fsync on, %d steps, Poisson arrivals for %v then %v for stragglers; %d seeds per cell, values are median over seeds\n", n, window, grace, len(seeds))
	fmt.Println("| strategy | group commit | offered wf/s | completed (min over seeds) | achieved wf/s | p50 ms | p99 ms | longest single fsync, ms (max over seeds) |\n|---|---|---|---|---|---|---|---|")
	for _, group := range []bool{false, true} {
		for _, st := range loadStrategies {
			for _, rate := range rates {
				var fr, ach, q50, q99, msy []float64
				for _, seed := range seeds {
					sent, f, a, p50, p99, ms := openLoopOnce(st, n, rate, group, seed, window, grace)
					fmt.Fprintf(out, "%s,%v,%d,%d,%d,%.3f,%.1f,%.1f,%.1f,%.1f\n", st, group, rate, seed, sent, f, a, p50, p99, ms)
					fr, ach, q50, q99, msy = append(fr, f), append(ach, a), append(q50, p50), append(q99, p99), append(msy, ms)
				}
				_, fmin, _ := med(fr)
				a, _, _ := med(ach)
				m50, _, _ := med(q50)
				m99, _, _ := med(q99)
				_, _, smax := med(msy)
				fmt.Printf("| %s | %v | %d | %.0f%% | %.0f | %.1f | %.1f | %.0f |\n", st, group, rate, fmin*100, a, m50, m99, smax)
			}
		}
	}
}
