package main

// A sink that can itself crash. The sink runs as its own OS process with its
// state in an on-disk log, and can be told to SIGKILL itself at a named point
// inside one effect. A supervisor in the harness restarts it; the workflow
// server keeps retrying the effect call until the sink answers.

import (
	"bytes"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type diskSink struct {
	mu      sync.Mutex
	idem    bool // honour idempotency keys
	atomic  bool // write effect and key as ONE log record (true) or two (false)
	f       *os.File
	value   map[string]int
	keys    map[string]int
	armPt   string // one-shot fault, lost on restart
	armStep int
	latency time.Duration // simulated time to perform the effect, before it is applied
}

func (d *diskSink) hit(point string, step int) {
	if d.armPt == point && d.armStep == step {
		syscall.Kill(os.Getpid(), syscall.SIGKILL)
		select {}
	}
}

func (d *diskSink) apply(wf string, step int, key string) int {
	if d.latency > 0 {
		time.Sleep(d.latency)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.hit("sink_before_apply", step)
	if d.idem && key != "" {
		if v, ok := d.keys[key]; ok {
			return v
		}
	}
	d.value[wf]++
	v := d.value[wf]
	if d.idem && key != "" && d.atomic {
		fmt.Fprintf(d.f, "eff %s %d %d %s\n", wf, step, v, key) // effect and key in one write
		d.keys[key] = v
	} else {
		fmt.Fprintf(d.f, "eff %s %d %d\n", wf, step, v)
		if d.idem && key != "" {
			d.hit("sink_between_effect_and_key", step)
			fmt.Fprintf(d.f, "key %s %d\n", key, v) // key recorded separately, after the effect
			d.keys[key] = v
		}
	}
	d.hit("sink_after_apply", step)
	return v
}

func sinkMain(args []string) {
	fs := flag.NewFlagSet("sink", flag.ExitOnError)
	dir := fs.String("dir", "", "")
	idem := fs.Bool("idem", false, "")
	atomic := fs.Bool("atomic", true, "")
	latency := fs.Duration("latency", 0, "")
	fs.Parse(args)
	d := &diskSink{idem: *idem, atomic: *atomic, value: map[string]int{}, keys: map[string]int{}, latency: *latency}
	path := *dir + "/sink.wal"
	data, _ := os.ReadFile(path)
	for _, line := range bytes.Split(data, []byte("\n")) {
		f := strings.Fields(string(line))
		switch {
		case len(f) >= 4 && f[0] == "eff":
			v, _ := strconv.Atoi(f[3])
			d.value[f[1]] = v
			if len(f) == 5 {
				d.keys[f[4]] = v
			}
		case len(f) == 3 && f[0] == "key":
			v, _ := strconv.Atoi(f[2])
			d.keys[f[1]] = v
		}
	}
	var err error
	d.f, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	must(err)
	go func() {
		for os.Getppid() != 1 {
			time.Sleep(time.Second)
		}
		os.Exit(0)
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("/apply", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		st, _ := strconv.Atoi(q.Get("step"))
		fmt.Fprint(w, d.apply(q.Get("wf"), st, q.Get("key")))
	})
	mux.HandleFunc("/arm", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		d.mu.Lock()
		d.armPt = q.Get("point")
		d.armStep, _ = strconv.Atoi(q.Get("step"))
		d.mu.Unlock()
	})
	sock := *dir + "/sink.sock"
	os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	must(err)
	must(http.Serve(ln, mux))
}

// ---------------------------------------------------------------- supervisor

type sinkSup struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	kills   int
	stopped bool
	done    chan struct{}
}

// kill sends SIGKILL to the current sink process from outside.
func (s *sinkSup) kill() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stopped {
		s.cmd.Process.Kill()
	}
}

func (s *sinkSup) stop() {
	s.mu.Lock()
	s.stopped = true
	s.cmd.Process.Kill()
	s.mu.Unlock()
	<-s.done
}

func waitSock(sock string) {
	deadline := time.Now().Add(20 * time.Second)
	for {
		c, err := net.Dial("unix", sock)
		if err == nil {
			c.Close()
			return
		}
		if time.Now().After(deadline) {
			panic("socket never came up: " + sock)
		}
		time.Sleep(200 * time.Microsecond)
	}
}

// newProcExtSink builds a harness whose sink is a separate, restartable process.
func newProcExtSink(strat Strategy, n int, idem, atomic bool) *Proc {
	return newProcExtSinkLat(strat, n, idem, atomic, 0)
}

func newProcExtSinkLat(strat Strategy, n int, idem, atomic bool, latency time.Duration) *Proc {
	dir, err := os.MkdirTemp("", "wf")
	must(err)
	p := &Proc{strat: strat, n: n, dir: dir, client: unixClient(dir+"/server.sock", false)}
	exe, err := os.Executable()
	must(err)
	start := func() *exec.Cmd {
		cmd := exec.Command(exe, "sink", "-dir", dir, fmt.Sprintf("-idem=%v", idem), fmt.Sprintf("-atomic=%v", atomic), "-latency", latency.String())
		cmd.Stderr = os.Stderr
		must(cmd.Start())
		return cmd
	}
	sup := &sinkSup{done: make(chan struct{}), cmd: start()}
	waitSock(dir + "/sink.sock")
	p.sup = sup
	go func() {
		cmd := sup.cmd
		for {
			cmd.Wait()
			sup.mu.Lock()
			if sup.stopped {
				sup.mu.Unlock()
				close(sup.done)
				return
			}
			sup.kills++
			cmd = start()
			sup.cmd = cmd
			sup.mu.Unlock()
		}
	}()
	return p
}

// sinkFromLog rebuilds the oracle's ground truth from the sink's on-disk log.
func sinkFromLog(path string) *Sink {
	s := &Sink{applied: map[string]int{}}
	data, _ := os.ReadFile(path)
	for _, line := range bytes.Split(data, []byte("\n")) {
		if f := strings.Fields(string(line)); len(f) >= 4 && f[0] == "eff" {
			s.applied[f[1]+"/"+f[2]]++
		}
	}
	return s
}

// ---------------------------------------------------------------- experiment 9
// Kill the sink (not the server) at three points inside one effect.
func sinkCrash() {
	const n = 3
	must(os.MkdirAll("traces-sink", 0o755))
	type variant struct {
		name   string
		st     Strategy
		idem   bool
		atomic bool
	}
	vs := []variant{
		{"retry", Retry, false, true}, {"dedup", Dedup, false, true}, {"steps", Steps, false, true},
		{"steps-commit-first", CommitFirst, false, true},
		{"steps-idem, sink records key with effect", StepsIdem, true, true},
		{"steps-idem, sink records key after effect", StepsIdem, true, false},
	}
	out, err := os.Create("results/sink_crash.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "variant,point,step,sink_processes_killed,duplicate_effects,missing_effects,incorrect_responses,recovered,client_attempts")
	fmt.Println("\nsink process killed with SIGKILL inside one effect (server never crashes). Cell = duplicate / missing / incorrect responses; 'not reached' = that point does not exist for this sink, so nothing was killed.")
	hdr := "| sink fault point |"
	sep := "|---|"
	for _, v := range vs {
		hdr += " " + v.name + " |"
		sep += "---|"
	}
	fmt.Println(hdr + "\n" + sep)
	ctl := func(dir string) *http.Client { return unixClient(dir+"/sink.sock", false) }
	for _, pt := range []string{"sink_before_apply", "sink_between_effect_and_key", "sink_after_apply"} {
		for step := 0; step < n; step++ {
			row := fmt.Sprintf("| %s:%d |", pt, step)
			for vi, v := range vs {
				p := newProcExtSink(v.st, n, v.idem, v.atomic)
				p.spawn()
				resp, err := ctl(p.dir).Post(fmt.Sprintf("http://unix/arm?point=%s&step=%d", pt, step), "text/plain", nil)
				must(err)
				resp.Body.Close()
				o := runClient(p, nil, "wf-1", nil, false, 10)
				log, _ := os.ReadFile(p.dir + "/sink.wal")
				vd := oracle(sinkFromLog(p.dir+"/sink.wal"), "wf-1", n, o)
				p.sup.mu.Lock()
				kills := p.sup.kills
				p.sup.mu.Unlock()
				must(os.WriteFile(fmt.Sprintf("traces-sink/v%d_%s__%s_%d.log", vi+1, v.st, pt, step),
					append([]byte(fmt.Sprintf("# %s; sink killed %d time(s) at %s:%d; oracle: duplicate=%d missing=%d incorrect_responses=%d\n# sink log follows (eff <workflow> <step> <resource value> [key] | key <key> <value>)\n", v.name, kills, pt, step, vd.Dup, vd.Missing, vd.Incorrect)), log...), 0o644))
				p.stop()
				fmt.Fprintf(out, "%q,%s,%d,%d,%d,%d,%d,%v,%d\n", v.name, pt, step, kills, vd.Dup, vd.Missing, vd.Incorrect, vd.Recovered, o.Attempts)
				cell := fmt.Sprintf("**%d/%d/%d**", vd.Dup, vd.Missing, vd.Incorrect)
				if vd.Dup+vd.Missing+vd.Incorrect == 0 {
					cell = "ok"
				}
				if kills == 0 {
					cell = "not reached"
				}
				row += " " + cell + " |"
			}
			fmt.Println(row)
		}
	}
}

// ---------------------------------------------------------------- experiment 10
// Checkpointing and log truncation.
func checkpoint() {
	const n = 4
	out, err := os.Create("results/checkpoint.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "strategy,mode,completed_workflows_in_log,log_bytes_before,log_bytes_after,first_restart_us,median_later_restart_us")
	fmt.Println("\nrestart time with checkpointing (first restart writes the checkpoint; later = median of 6 restarts after it)")
	fmt.Println("| strategy | mode | completed workflows | log before (KB) | log after (KB) | first restart (ms) | later restarts (ms) |\n|---|---|---|---|---|---|---|")
	type mode struct {
		name    string
		compact bool
		retain  int
	}
	for _, st := range []Strategy{Dedup, Steps} {
		for _, k := range []int{10000, 100000, 300000} {
			for _, m := range []mode{{"no checkpoint", false, 0}, {"checkpoint, keep all", true, 0}, {"checkpoint, keep last 10,000", true, 10000}} {
				p := newProc(st, n, false, false, 0)
				p.compact, p.retain = m.compact, m.retain
				var b strings.Builder
				for w := 0; w < k; w++ {
					if st == Dedup {
						fmt.Fprintf(&b, "resp pre-%d %d\n", w, n)
					} else {
						for i := 0; i < n; i++ {
							fmt.Fprintf(&b, "step pre-%d %d %d\n", w, i, i+1)
						}
					}
				}
				must(os.WriteFile(p.dir+"/progress.wal", []byte(b.String()), 0o644))
				var ts []time.Duration
				for r := 0; r < 7; r++ {
					t0 := time.Now()
					p.spawn()
					ts = append(ts, time.Since(t0))
					if r == 0 {
						o := runClient(p, nil, "new", nil, false, 3)
						if v := oracle(p.sink, "new", n, o); v.Dup+v.Missing+v.Incorrect > 0 || !v.Recovered {
							panic("server broken after checkpoint")
						}
					}
					p.ch.cmd.Process.Kill()
					<-p.ch.dead
				}
				fi, err := os.Stat(p.dir + "/progress.wal")
				must(err)
				p.stop()
				first, later := float64(ts[0].Microseconds()), pct(ts[1:], 0.5)
				fmt.Fprintf(out, "%s,%q,%d,%d,%d,%.0f,%.0f\n", st, m.name, k, b.Len(), fi.Size(), first, later)
				fmt.Printf("| %s | %s | %d | %.0f | %.0f | %.1f | %.1f |\n", st, m.name, k, float64(b.Len())/1024, float64(fi.Size())/1024, first/1000, later/1000)
			}
		}
	}

	// What truncation costs: a repeated request for a workflow the engine has forgotten.
	const m = 3
	exp, err := os.Create("results/checkpoint_expiry.csv")
	must(err)
	defer exp.Close()
	fmt.Fprintln(exp, "strategy,request,duplicate_effects,missing_effects,incorrect_responses")
	fmt.Println("\nrepeated request after a checkpoint that keeps only the last 2 completed workflows (4 workflows run, server restarted, then the request is repeated)")
	fmt.Println("| strategy | repeat of a forgotten workflow | repeat of a retained workflow |\n|---|---|---|")
	for _, st := range []Strategy{Dedup, Steps, StepsIdem} {
		p := newProc(st, m, false, false, 0)
		p.compact, p.retain = true, 2
		p.spawn()
		for _, id := range []string{"a", "b", "c", "d"} {
			runClient(p, nil, id, nil, false, 3)
		}
		p.kill()
		<-p.ch.dead
		cells := ""
		for _, id := range []string{"a", "d"} {
			o := runClient(p, nil, id, nil, false, 5) // first attempt finds the server dead and restarts it
			v := oracle(p.sink, id, m, o)
			fmt.Fprintf(exp, "%s,%s,%d,%d,%d\n", st, map[string]string{"a": "forgotten", "d": "retained"}[id], v.Dup, v.Missing, v.Incorrect)
			c := fmt.Sprintf("**%d duplicate effects, %d incorrect response**", v.Dup, v.Incorrect)
			if v.Dup+v.Missing+v.Incorrect == 0 {
				c = "ok"
			}
			cells += " " + c + " |"
		}
		p.stop()
		fmt.Printf("| %s |%s\n", st, cells)
	}
}
