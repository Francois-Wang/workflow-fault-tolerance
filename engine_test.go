package main

import (
	"fmt"
	"math/rand"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func run1(st Strategy, pt string, step int, dup bool) Verdict {
	s := newSystem(st, 3, "", false, 0, false)
	var f *Fault
	if pt != "" {
		f = &Fault{point: pt, step: step}
	}
	o := runClient(s, nil, "wf", f, dup, 10)
	return oracle(s.sink, "wf", 3, o)
}

// The boundary results the project is built around.
func TestBoundaries(t *testing.T) {
	cases := []struct {
		st        Strategy
		pt        string
		step      int
		dup       bool
		wantDup   int
		wantMiss  int
		wantClean bool
	}{
		{Retry, "reply_lost", -1, false, 3, 0, false},        // lost reply re-runs every effect
		{Retry, "", -1, true, 3, 0, false},                   // repeated request re-runs every effect
		{Dedup, "reply_lost", -1, false, 0, 0, true},         // dedup fixes the lost reply
		{Dedup, "", -1, true, 0, 0, true},                    // ... and the repeated request
		{Dedup, "after_effect", 1, false, 2, 0, false},       // but not a crash mid-workflow
		{Steps, "after_commit", 1, false, 0, 0, true},        // step tracking resumes cleanly
		{Steps, "after_effect", 1, false, 1, 0, false},       // the uncertain window: effect done, commit not
		{CommitFirst, "after_commit", 1, false, 0, 1, false}, // reordering trades the duplicate for a missing effect
		{StepsIdem, "after_effect", 1, false, 0, 0, true},    // idempotency key closes the window
		{StepsIdem, "before_commit", 2, false, 0, 0, true},
	}
	for _, c := range cases {
		v := run1(c.st, c.pt, c.step, c.dup)
		clean := v.Dup+v.Missing+v.Incorrect == 0
		if v.Dup != c.wantDup || v.Missing != c.wantMiss || clean != c.wantClean || !v.Recovered {
			t.Errorf("%s %s:%d dup=%v: got %+v", c.st, c.pt, c.step, c.dup, v)
		}
	}
}

// Same seed, same outcome: a random-fault execution is replayable.
func TestReplayable(t *testing.T) {
	once := func() Verdict {
		s := newSystem(Steps, 6, "", false, 0, false)
		f := &Fault{rng: rand.New(rand.NewSource(42)), p: 0.2, max: 20}
		return oracle(s.sink, "wf", 6, runClient(s, nil, "wf", f, false, 100))
	}
	a, b := once(), once()
	if a != b {
		t.Fatalf("not deterministic: %+v vs %+v", a, b)
	}
}

// The test binary doubles as the real server process.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		serveMain(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "sink" {
		sinkMain(os.Args[2:])
		return
	}
	os.Exit(m.Run())
}

// A real server process killed with SIGKILL shows the same boundary.
func TestRealSIGKILL(t *testing.T) {
	for _, c := range []struct {
		st      Strategy
		wantDup int
	}{{Steps, 1}, {StepsIdem, 0}} {
		p := newProc(c.st, 3, false, false, 0)
		p.spawn()
		o := runClient(p, nil, "wf", &Fault{point: "after_effect", step: 1}, false, 10)
		v := oracle(p.sink, "wf", 3, o)
		kills := len(p.restarts)
		p.stop()
		if v.Dup != c.wantDup || v.Missing != 0 || !v.Recovered || kills != 1 {
			t.Errorf("%s: got %+v with %d kills", c.st, v, kills)
		}
	}
}

// Group commit must not lose or tear records under concurrency.
func TestGroupCommit(t *testing.T) {
	dir := t.TempDir()
	w := newWAL(dir+"/g.wal", true)
	w.group = true
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for k := 0; k < 25; k++ {
				w.commit(fmt.Sprintf("rec %d %d", g, k))
			}
		}(g)
	}
	wg.Wait()
	data, _ := os.ReadFile(dir + "/g.wal")
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 400 || w.fsyncs >= 400 || w.fsyncs == 0 {
		t.Fatalf("got %d records in %d fsyncs", len(lines), w.fsyncs)
	}
	for _, l := range lines {
		if len(strings.Fields(l)) != 3 {
			t.Fatalf("torn record %q", l)
		}
	}
}

// A sink that records the key separately from the effect reopens the window;
// one that records them together does not.
func TestSinkCrash(t *testing.T) {
	for _, c := range []struct {
		atomic  bool
		wantDup int
	}{{true, 0}, {false, 1}} {
		p := newProcExtSink(StepsIdem, 3, true, c.atomic)
		p.spawn()
		resp, err := unixClient(p.dir+"/sink.sock", false).Post("http://unix/arm?point=sink_between_effect_and_key&step=1", "text/plain", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		o := runClient(p, nil, "wf", nil, false, 10)
		v := oracle(sinkFromLog(p.dir+"/sink.wal"), "wf", 3, o)
		p.stop()
		if v.Dup != c.wantDup || v.Missing != 0 || !v.Recovered {
			t.Errorf("atomic=%v: got %+v", c.atomic, v)
		}
	}
}

// Checkpointing with truncation forgets old workflows; without it nothing is lost.
func TestCheckpoint(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/p.wal"
	os.WriteFile(path, []byte("step a 0 1\nstep a 1 2\nstep b 0 1\nstep b 1 2\nstep c 0 1\n"), 0o644)
	st := openStore(path, false, 2, true, 0)
	if len(st.Steps("a")) != 2 || len(st.Steps("b")) != 2 || len(st.Steps("c")) != 1 {
		t.Fatalf("checkpoint lost state: %v %v %v", st.Steps("a"), st.Steps("b"), st.Steps("c"))
	}
	st = openStore(path, false, 2, true, 1) // reopen the checkpointed log, keep 1
	if len(st.Steps("a")) != 0 || len(st.Steps("b")) != 2 || st.Steps("b")[1] != 2 || len(st.Steps("c")) != 1 {
		t.Fatalf("truncation wrong: %v %v %v", st.Steps("a"), st.Steps("b"), st.Steps("c"))
	}
}

// Periodic checkpoints under concurrent commits must not lose or reorder
// committed state, and retention must keep exactly the most recent workflows.
func TestPeriodicCheckpoint(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/p.wal"
	st := openStore(path, false, 3, false, 0)
	st.ckEvery = 7
	st.wal.group = true
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for k := 0; k < 20; k++ {
				id := fmt.Sprintf("g%d-%d", g, k)
				for i := 0; i < 3; i++ {
					st.CommitStep(id, i, i+1)
				}
			}
		}(g)
	}
	wg.Wait()
	if st.ckCount == 0 {
		t.Fatal("no checkpoint taken")
	}
	re := openStore(path, false, 3, false, 0)
	for g := 0; g < 8; g++ {
		for k := 0; k < 20; k++ {
			if sv := re.Steps(fmt.Sprintf("g%d-%d", g, k)); len(sv) != 3 || sv[2] != 3 {
				t.Fatalf("workflow g%d-%d lost after checkpoints: %v", g, k, sv)
			}
		}
	}
	// retention: keep only the last 5 completed
	st2 := openStore(path, false, 3, true, 5)
	kept := 0
	for g := 0; g < 8; g++ {
		for k := 0; k < 20; k++ {
			if len(st2.Steps(fmt.Sprintf("g%d-%d", g, k))) == 3 {
				kept++
			}
		}
	}
	if kept != 5 {
		t.Fatalf("retention kept %d workflows, want 5", kept)
	}
}

// An expired key no longer suppresses a replayed effect.
func TestKeyExpiry(t *testing.T) {
	s := newSystem(StepsIdem, 3, "", false, 0, false)
	var clock int64
	s.sink.clock, s.sink.keyAt, s.sink.keyTTL = &clock, map[string]int64{}, 10
	if _, err := s.Handle("a", &Fault{point: "after_effect", step: 1}); err == nil {
		t.Fatal("expected crash")
	}
	clock = 5 // retry within the window: suppressed
	s.Handle("a", nil)
	if s.sink.applied["a/1"] != 1 {
		t.Fatalf("within window: applied %d times", s.sink.applied["a/1"])
	}
	if _, err := s.Handle("b", &Fault{point: "after_effect", step: 1}); err == nil {
		t.Fatal("expected crash")
	}
	clock = 100 // retry after the window: duplicate
	s.Handle("b", nil)
	if s.sink.applied["b/1"] != 2 {
		t.Fatalf("after window: applied %d times, want 2", s.sink.applied["b/1"])
	}
}

// Two overlapping executors that both crash after committing step 0 make
// plain step tracking with keys skip a step; the conditional commit does not.
func TestOverlapConditionalCommit(t *testing.T) {
	for _, c := range []struct {
		st       Strategy
		wantMiss int
	}{{StepsIdem, 1}, {StepsIdemCAS, 0}} {
		s := newSystem(c.st, 4, "", false, 2*time.Millisecond, false)
		v, _ := overlapOnce(s, "wf", 4, []time.Duration{0, 500 * time.Microsecond},
			[]*Fault{{point: "after_commit", step: 0}, {point: "after_commit", step: 0}})
		if v.Missing != c.wantMiss || v.Dup != 0 || !v.Recovered {
			t.Errorf("%s: got %+v, want %d missing", c.st, v, c.wantMiss)
		}
	}
}

// Real workflows (experiment 20a): which steps a strategy leaves exposed.
func TestRealWorkloads(t *testing.T) {
	wl := func(name string) *Workload {
		for i := range realWorkloads {
			if realWorkloads[i].Name == name {
				return &realWorkloads[i]
			}
		}
		t.Fatalf("no workload %s", name)
		return nil
	}
	v := func(label string) wlVariant {
		for _, x := range wlVariants {
			if x.label == label {
				return x
			}
		}
		t.Fatalf("no variant %s", label)
		return wlVariant{}
	}
	one := func(w *Workload, label, pt string, step int) wlVerdict {
		s := newWLServer(w, v(label), nil, nil)
		o, br := wlClient(s, "wf", &crashPlan{point: pt, step: step}, false, 10)
		return wlOracle(s.world, w, "wf", o, br)
	}
	cases := []struct {
		wl, variant, pt string
		step            int
		wantDup         []int
		wantMiss        []int
	}{
		// Rocket Rides as built: Stripe's key covers the charge, nothing covers the email
		{"rocket-rides", "steps-idem-cas", "after_effect", 1, nil, nil},
		{"rocket-rides", "steps-idem-cas", "after_effect", 3, []int{3}, nil},
		// its local writes share a transaction with the recovery point
		{"rocket-rides", "steps", "before_commit", 0, nil, nil},
		{"rocket-rides", "dedup", "after_effect", 1, []int{0, 1}, nil},
		// the bank's reference IDs make the transfer safe
		{"money-transfer", "steps-idem-cas", "after_effect", 0, nil, nil},
		{"money-transfer", "steps", "after_effect", 0, []int{0}, nil},
		// an upsert is safe to repeat only with the recorded ID
		{"compose-post", "steps", "after_effect", 3, nil, nil},
		{"compose-post", "retry", "after_effect", 3, []int{1, 3}, nil},
		{"compose-post", "steps-idem-cas", "after_effect", 4, []int{4}, nil},
		{"compose-post", "steps-idem-cas+app-keys", "after_effect", 4, nil, nil},
		{"hotel-reserve", "steps-commit-first", "after_commit", 1, nil, []int{1}},
	}
	for _, c := range cases {
		got := one(wl(c.wl), c.variant, c.pt, c.step)
		// fmt prints a nil and an empty slice the same way
		if fmt.Sprint(got.DupSteps) != fmt.Sprint(c.wantDup) || fmt.Sprint(got.MissSteps) != fmt.Sprint(c.wantMiss) || !got.Recovered {
			t.Errorf("%s %s %s:%d: duplicated %v (want %v), missing %v (want %v)", c.wl, c.variant, c.pt, c.step, got.DupSteps, c.wantDup, got.MissSteps, c.wantMiss)
		}
	}
	// The lock (Rocket Rides' locked_at) turns a concurrent request into 409.
	s := newWLServer(wl("money-transfer"), wlVariant{label: "lock", strat: StepsIdemCAS, lockS: 90}, nil, nil)
	if s.acquire("wf") == 0 {
		t.Fatal("first acquire failed")
	}
	if _, err := s.handle("wf", nil); err != errConflict {
		t.Errorf("concurrent request: got %v, want 409 Conflict", err)
	}
}
