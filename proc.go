package main

// Real-process harness. The workflow server runs as a separate OS process
// with its progress log on disk. A crash is a real SIGKILL: either the
// server kills itself at a named fault point (deterministic), or the harness
// kills it at arbitrary times from outside (asynchronous). The effect sink
// lives in the harness process, reached over a Unix socket, so it survives
// every server crash.

import (
	"context"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

func unixClient(sock string, keepAlive bool) *http.Client {
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
		DisableKeepAlives:   !keepAlive,
		MaxIdleConnsPerHost: 64,
	}}
}

// ---------------------------------------------------------------- server process

type remoteSink struct{ c *http.Client }

func (r *remoteSink) post(path string, q url.Values) string {
	// If the sink is down (it may have crashed), keep retrying the same call.
	// This is a retry at the level of one effect: it carries the same
	// idempotency key if the strategy uses one, and nothing otherwise.
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := r.c.Post("http://unix"+path+"?"+q.Encode(), "text/plain", nil)
		if err == nil {
			b, rerr := io.ReadAll(resp.Body)
			resp.Body.Close()
			if rerr == nil && resp.StatusCode == 200 {
				return string(b)
			}
		}
		if time.Now().After(deadline) {
			fmt.Fprintln(os.Stderr, "server: sink unreachable:", err)
			os.Exit(3)
		}
		time.Sleep(time.Millisecond)
	}
}

func (r *remoteSink) Apply(wf string, step int, key string, _ *Trace) int {
	v, _ := strconv.Atoi(r.post("/apply", url.Values{"wf": {wf}, "step": {strconv.Itoa(step)}, "key": {key}}))
	return v
}

func (r *remoteSink) trace(kind, wf string, step int, detail string) {
	r.post("/trace", url.Values{"kind": {kind}, "wf": {wf}, "step": {strconv.Itoa(step)}, "detail": {detail}})
}

func serveMain(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	strat := fs.String("strategy", "steps", "")
	n := fs.Int("n", 3, "")
	dir := fs.String("dir", "", "")
	fsync := fs.Bool("fsync", true, "")
	trace := fs.Bool("trace", false, "")
	compact := fs.Bool("compact", false, "")
	retain := fs.Int("retain", 0, "")
	fs.Parse(args)

	rs := &remoteSink{c: unixClient(*dir+"/sink.sock", true)}
	s := &Server{strat: Strategy(*strat), n: *n, store: openStore(*dir+"/progress.wal", *fsync, *n, *compact, *retain), eff: rs, kill: true}
	if *trace {
		s.tr = &Trace{remote: rs.trace}
	}
	go func() { // exit if the harness disappears
		for os.Getppid() != 1 {
			time.Sleep(time.Second)
		}
		os.Exit(0)
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("/run", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var f *Fault
		if pt := q.Get("point"); pt != "" {
			st, _ := strconv.Atoi(q.Get("step"))
			f = &Fault{point: pt, step: st}
		} else if p, _ := strconv.ParseFloat(q.Get("p"), 64); p > 0 {
			seed, _ := strconv.ParseInt(q.Get("seed"), 10, 64)
			f = &Fault{rng: rand.New(rand.NewSource(seed)), p: p, max: 1}
		}
		resp, err := s.Handle(q.Get("id"), f)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, resp.Value)
	})
	sock := *dir + "/server.sock"
	os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	must(err)
	must(http.Serve(ln, mux))
}

// ---------------------------------------------------------------- harness side

type child struct {
	cmd  *exec.Cmd
	dead chan struct{}
	err  error
}

type Proc struct {
	strat  Strategy
	n      int
	fsync  bool
	dir    string
	sink   *Sink
	tr     *Trace
	client *http.Client
	ln     net.Listener

	compact bool     // server checkpoints its log at startup
	retain  int      // ... keeping only this many completed workflows (0 = all)
	sup     *sinkSup // set when the sink is its own process

	mu       sync.RWMutex // write-held while the server is being restarted
	ch       *child
	gen      int
	killAt   time.Time
	restarts []time.Duration // crash (or its detection) -> new server accepting requests
}

func newProc(strat Strategy, n int, fsync, trace bool, latency time.Duration) *Proc {
	dir, err := os.MkdirTemp("", "wf")
	must(err)
	p := &Proc{strat: strat, n: n, fsync: fsync, dir: dir,
		sink: &Sink{idempotent: strat == StepsIdem, value: map[string]int{}, applied: map[string]int{},
			attempts: map[string]int{}, keys: map[string]int{}, wal: newWAL("", false), latency: latency},
		client: unixClient(dir+"/server.sock", false)}
	if trace {
		p.tr = &Trace{}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/apply", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		st, _ := strconv.Atoi(q.Get("step"))
		fmt.Fprint(w, p.sink.Apply(q.Get("wf"), st, q.Get("key"), p.tr))
	})
	mux.HandleFunc("/trace", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		st, _ := strconv.Atoi(q.Get("step"))
		p.tr.add(q.Get("kind"), q.Get("wf"), st, q.Get("detail"))
	})
	p.ln, err = net.Listen("unix", dir+"/sink.sock")
	must(err)
	go http.Serve(p.ln, mux)
	return p
}

// spawn starts a server process and waits until it accepts connections.
// Caller must hold p.mu for writing, or be the only user.
func (p *Proc) spawn() {
	exe, err := os.Executable()
	must(err)
	cmd := exec.Command(exe, "serve", "-strategy", string(p.strat), "-n", strconv.Itoa(p.n), "-dir", p.dir,
		fmt.Sprintf("-fsync=%v", p.fsync), fmt.Sprintf("-trace=%v", p.tr != nil),
		fmt.Sprintf("-compact=%v", p.compact), "-retain", strconv.Itoa(p.retain))
	cmd.Stderr = os.Stderr
	must(cmd.Start())
	c := &child{cmd: cmd, dead: make(chan struct{})}
	go func() { c.err = cmd.Wait(); close(c.dead) }()
	p.ch = c
	deadline := time.Now().Add(20 * time.Second)
	for {
		conn, err := net.Dial("unix", p.dir+"/server.sock")
		if err == nil {
			conn.Close()
			return
		}
		select {
		case <-c.dead:
			panic(fmt.Sprintf("server exited during startup: %v", c.err))
		default:
		}
		if time.Now().After(deadline) {
			panic("server did not start")
		}
		time.Sleep(200 * time.Microsecond)
	}
}

// recover restarts the server if generation gen is dead.
func (p *Proc) recover(gen int, id string) {
	t0 := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gen != gen {
		return // someone else already restarted it
	}
	select {
	case <-p.ch.dead:
	case <-time.After(2 * time.Second):
		return // server is alive; the request itself was lost
	}
	old := p.ch
	if !p.killAt.IsZero() {
		t0 = p.killAt
		p.killAt = time.Time{}
	}
	p.spawn()
	p.gen++
	p.restarts = append(p.restarts, time.Since(t0))
	p.tr.add("restart", id, -1, fmt.Sprintf("server pid %d exited (%v); new server pid %d started and replayed the on-disk progress log",
		old.cmd.Process.Pid, old.err, p.ch.cmd.Process.Pid))
}

// Handle sends one request to the server process.
func (p *Proc) Handle(id string, f *Fault) (Response, error) {
	p.mu.RLock()
	gen := p.gen
	p.mu.RUnlock()
	q := url.Values{"id": {id}}
	if f != nil {
		if f.rng != nil {
			if f.crashes < f.max {
				q.Set("p", strconv.FormatFloat(f.p, 'g', -1, 64))
				q.Set("seed", strconv.FormatInt(f.rng.Int63(), 10))
			}
		} else if !f.fired {
			q.Set("point", f.point)
			q.Set("step", strconv.Itoa(f.step))
		}
	}
	fail := func() {
		if f != nil {
			if f.rng != nil {
				f.crashes++
			} else {
				f.fired = true
			}
		}
	}
	resp, err := p.client.Post("http://unix/run?"+q.Encode(), "text/plain", nil)
	if err != nil {
		fail()
		p.recover(gen, id)
		return Response{}, errCrash
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		fail()
		p.recover(gen, id)
		return Response{}, errCrash
	}
	if resp.StatusCode != 200 {
		fail()
		return Response{}, errLost
	}
	v, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return Response{Completed: true, Value: v}, nil
}

// kill sends SIGKILL to the current server process from outside.
func (p *Proc) kill() {
	p.mu.RLock()
	defer p.mu.RUnlock()
	select {
	case <-p.ch.dead:
		return
	default:
	}
	if p.killAt.IsZero() {
		p.killAt = time.Now()
	}
	p.ch.cmd.Process.Kill()
}

func (p *Proc) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ch.cmd.Process.Kill()
	<-p.ch.dead
	if p.ln != nil {
		p.ln.Close()
	}
	if p.sup != nil {
		p.sup.stop()
	}
	os.RemoveAll(p.dir)
}

// ---------------------------------------------------------------- experiment 5
// The failure matrix again, with a real server process and real SIGKILLs,
// checked cell by cell against the in-process simulation.
func realMatrix() {
	const n = 3
	must(os.MkdirAll("traces-real", 0o755))
	pts := []point{{"none", -1}}
	for i := 0; i < n; i++ {
		for _, nm := range []string{"before_effect", "after_effect", "before_commit", "after_commit"} {
			pts = append(pts, point{nm, i})
		}
	}
	pts = append(pts, point{"before_complete_commit", -1}, point{"after_complete_commit", -1},
		point{"reply_lost", -1}, point{"dup_request", -1})
	out, err := os.Create("results/real_matrix.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,point,duplicate_effects,missing_effects,incorrect_responses,recovered,attempts,server_processes_killed,matches_simulation")
	cells, mismatches, kills := 0, 0, 0
	for _, pt := range pts {
		for _, st := range strategies {
			mk := func() *Fault {
				if pt.name == "none" || pt.name == "dup_request" {
					return nil
				}
				return &Fault{point: pt.name, step: pt.step}
			}
			// simulation
			s := newSystem(st, n, "", false, 0, false)
			sim := oracle(s.sink, "wf-1", n, runClient(s, nil, "wf-1", mk(), pt.name == "dup_request", 10))
			// real process
			p := newProc(st, n, true, true, 0)
			p.spawn()
			o := runClient(p, p.tr, "wf-1", mk(), pt.name == "dup_request", 10)
			v := oracle(p.sink, "wf-1", n, o)
			p.tr.add("oracle", "wf-1", -1, fmt.Sprintf("duplicate=%d missing=%d incorrect_responses=%d recovered=%v", v.Dup, v.Missing, v.Incorrect, v.Recovered))
			must(p.tr.save(fmt.Sprintf("traces-real/%s__%s.jsonl", st, strings.ReplaceAll(pt.String(), ":", "_"))))
			k := len(p.restarts)
			p.stop()
			cells++
			kills += k
			if v != sim {
				mismatches++
			}
			fmt.Fprintf(out, "%s,%s,%d,%d,%d,%v,%d,%d,%v\n", st, pt, v.Dup, v.Missing, v.Incorrect, v.Recovered, o.Attempts, k, v == sim)
		}
	}
	fmt.Printf("real-process failure matrix: %d cells, %d server processes killed with SIGKILL, %d cells differ from the simulation\n", cells, kills, mismatches)
}

// ---------------------------------------------------------------- experiment 6
// Concurrent clients; the harness SIGKILLs the server from outside at
// seeded-random times, so one crash aborts every in-flight workflow.
func realKill() {
	const n, clients, perClient = 6, 8, 60
	out, err := os.Create("results/real_kill.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,kill_seed,workflows,kills,duplicate_effects,missing_effects,incorrect_responses,unrecovered,wf_with_violation,wf_interrupted,median_wf_recovery_us,p99_wf_recovery_us,median_restart_us")
	brk, err := os.Create("results/real_kill_recovery.csv")
	must(err)
	defer brk.Close()
	fmt.Fprintln(brk, "strategy,kill_seed,wf_interrupted,wf_interrupted_more_than_once,median_recovery_us_single_interruption,median_recovery_us_all,mean_extra_effect_attempts_per_interrupted_wf")
	fmt.Printf("\nexternal SIGKILL at random times: %d clients, %d workflows of %d steps, 2 ms per effect, kill every 20-60 ms\n", clients, clients*perClient, n)
	fmt.Println("| strategy | kill seed | kills | duplicate effects | missing effects | incorrect responses | unrecovered | workflows with any violation | workflows interrupted | median workflow recovery (ms) | p99 (ms) | median server restart (ms) |\n|---|---|---|---|---|---|---|---|---|---|---|---|")
	var agg []string
	for _, st := range strategies {
		var aK, aI, aD, aM, aV, aU int
		var aRec []float64
		for _, seed := range []int64{1, 2, 3, 4, 5, 6, 7, 8} {
			p := newProc(st, n, false, false, 2*time.Millisecond)
			p.spawn()
			stop, done := make(chan struct{}), make(chan int)
			go func() {
				rng := rand.New(rand.NewSource(seed))
				k := 0
				for {
					select {
					case <-stop:
						done <- k
						return
					case <-time.After(time.Duration(20+rng.Intn(41)) * time.Millisecond):
						p.kill()
						k++
					}
				}
			}()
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
			kills := <-done
			var d, m, ic, u, viol, intr, multi, extra int
			var rec, rec1 []time.Duration
			for w := 0; w < clients; w++ {
				for k, o := range outs[w] {
					v := oracle(p.sink, fmt.Sprintf("c%d-wf%d", w, k), n, o)
					d, m, ic = d+v.Dup, m+v.Missing, ic+v.Incorrect
					if !v.Recovered {
						u++
					}
					if v.Dup+v.Missing+v.Incorrect > 0 || !v.Recovered {
						viol++
					}
					if o.Attempts > 1 {
						intr++
						rec = append(rec, o.Recovery)
						extra += p.sink.attempts[fmt.Sprintf("c%d-wf%d", w, k)] - n
						if o.Attempts == 2 {
							rec1 = append(rec1, o.Recovery)
						} else {
							multi++
						}
					}
				}
			}
			rs := append([]time.Duration(nil), p.restarts...)
			p.stop()
			row := fmt.Sprintf("%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%.0f,%.0f,%.0f", st, seed, clients*perClient, kills, d, m, ic, u, viol, intr, pct(rec, 0.5), pct(rec, 0.99), pct(rs, 0.5))
			aK, aI, aD, aM, aV, aU = aK+kills, aI+intr, aD+d, aM+m, aV+viol, aU+u
			aRec = append(aRec, pct(rec1, 0.5)/1000)
			fmt.Fprintf(brk, "%s,%d,%d,%d,%.0f,%.0f,%.2f\n", st, seed, intr, multi, pct(rec1, 0.5), pct(rec, 0.5), float64(extra)/float64(intr))
			fmt.Fprintln(out, row)
			fmt.Printf("| %s | %d | %d | %d | %d | %d | %d | %d | %d | %.1f | %.1f | %.1f |\n", st, seed, kills, d, m, ic, u, viol, intr, pct(rec, 0.5)/1000, pct(rec, 0.99)/1000, pct(rs, 0.5)/1000)
		}
		rm, rlo, rhi := med(aRec)
		agg = append(agg, fmt.Sprintf("| %s | %d | %d | %d | %d | %d | %d | %d | %.1f [%.1f-%.1f] |", st, clients*perClient*8, aK, aI, aD, aM, aV, aU, rm, rlo, rhi))
	}
	fmt.Println("\ntotals over 8 kill seeds")
	fmt.Println("| strategy | workflows | kills | workflows interrupted | duplicate effects | missing effects | workflows with any violation | unrecovered | median recovery after restart, ms: median over seeds [min-max] |\n|---|---|---|---|---|---|---|---|---|")
	for _, l := range agg {
		fmt.Println(l)
	}
}

// ---------------------------------------------------------------- experiment 8
// Restart cost against progress-log size. The log is pre-filled with
// synthetic records for already-completed workflows, in the store's own
// format; the measurement is process start to accepting connections.
func realReplay() {
	const n = 4
	out, err := os.Create("results/restart_vs_log.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,preloaded_workflows,log_records,log_bytes,median_restart_us,min_restart_us,max_restart_us")
	fmt.Println("\nserver restart time against progress-log size (median of 7 starts)")
	fmt.Println("| strategy | completed workflows in log | log records | log size (KB) | median restart (ms) | min-max (ms) |\n|---|---|---|---|---|---|")
	for _, st := range []Strategy{Retry, Dedup, Steps} {
		for _, k := range []int{0, 1000, 10000, 100000, 300000} {
			p := newProc(st, n, false, false, 0)
			var b strings.Builder
			recs := 0
			for w := 0; w < k; w++ {
				switch st {
				case Dedup:
					fmt.Fprintf(&b, "resp pre-%d %d\n", w, n)
					recs++
				case Steps:
					for i := 0; i < n; i++ {
						fmt.Fprintf(&b, "step pre-%d %d %d\n", w, i, i+1)
						recs++
					}
				}
			}
			must(os.WriteFile(p.dir+"/progress.wal", []byte(b.String()), 0o644))
			var ts []time.Duration
			for r := 0; r < 7; r++ {
				t0 := time.Now()
				p.spawn()
				ts = append(ts, time.Since(t0))
				if r == 0 { // the restarted server must still work
					o := runClient(p, nil, "new", nil, false, 3)
					if v := oracle(p.sink, "new", n, o); v.Dup+v.Missing+v.Incorrect > 0 || !v.Recovered {
						panic("server broken after replay")
					}
				}
				p.ch.cmd.Process.Kill()
				<-p.ch.dead
			}
			p.stop()
			m := pct(ts, 0.5)
			fmt.Fprintf(out, "%s,%d,%d,%d,%.0f,%d,%d\n", st, k, recs, b.Len(), m, ts[0].Microseconds(), ts[len(ts)-1].Microseconds())
			fmt.Printf("| %s | %d | %d | %.0f | %.1f | %.1f-%.1f |\n", st, k, recs, float64(b.Len())/1024, m/1000, float64(ts[0].Microseconds())/1000, float64(ts[len(ts)-1].Microseconds())/1000)
		}
	}
}
