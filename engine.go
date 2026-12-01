package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// ---------------------------------------------------------------- strategies

type Strategy string

const (
	Retry       Strategy = "retry"              // no durable state; client retries re-run everything
	Dedup       Strategy = "dedup"              // durable requestID -> completed response
	Steps       Strategy = "steps"              // effect, then durable per-step commit (at-least-once)
	CommitFirst Strategy = "steps-commit-first" // durable per-step commit, then effect (at-most-once)
	StepsIdem   Strategy = "steps-idem"         // Steps + per-step idempotency key honoured by the sink
	// StepsIdemCAS adds a conditional step commit to StepsIdem: step i is
	// recorded only if exactly i steps are recorded, so two executors of the
	// same workflow cannot both record the same step (experiment 19).
	StepsIdemCAS Strategy = "steps-idem-cas"
)

var strategies = []Strategy{Retry, Dedup, Steps, CommitFirst, StepsIdem}

func (s Strategy) tracksSteps() bool {
	return s == Steps || s == CommitFirst || s == StepsIdem || s == StepsIdemCAS
}

func (s Strategy) usesKeys() bool { return s == StepsIdem || s == StepsIdemCAS }

// ---------------------------------------------------------------- trace

type Event struct {
	Seq    int    `json:"seq"`
	Kind   string `json:"kind"`
	WF     string `json:"wf"`
	Step   int    `json:"step"`
	Detail string `json:"detail,omitempty"`
}

type Trace struct {
	mu     sync.Mutex
	events []Event
	// remote, if set, forwards events to the harness process instead of
	// recording them locally (used by the real server process, which may be
	// killed at any moment and so cannot own the trace).
	remote func(kind, wf string, step int, detail string)
}

func (t *Trace) add(kind, wf string, step int, detail string) {
	if t == nil {
		return
	}
	if t.remote != nil {
		t.remote(kind, wf, step, detail)
		return
	}
	t.mu.Lock()
	t.events = append(t.events, Event{len(t.events) + 1, kind, wf, step, detail})
	t.mu.Unlock()
}

func (t *Trace) save(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, e := range t.events {
		if err := enc.Encode(e); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------- durable log

// WAL is an append-only log. It counts durable writes, bytes and fsyncs. If f is nil
// the log is "durable" only in the simulated sense (it survives simulated
// crashes because it lives outside the executor), which is enough for the
// correctness experiments. The performance experiments use a real file.
type WAL struct {
	f      *os.File
	fsync  bool
	writes int64
	bytes  int64
	fsyncs int64

	mu sync.Mutex // default mode: one lock, one write, one fsync per record

	// Group commit: concurrent writers add their records to a shared batch;
	// one of them writes and fsyncs the whole batch, and every writer in the
	// batch returns only after that fsync.
	group    bool
	gmu      sync.Mutex
	gcond    *sync.Cond
	pending  []byte
	gen      int64 // id of the batch currently accepting records
	flushed  int64 // highest batch id that is durable
	flushing bool

	closed  atomic.Bool  // set by a benchmark to let queued writers drain without I/O
	maxSync atomic.Int64 // longest single fsync, nanoseconds
	syncNs  atomic.Int64 // total time spent inside fsync
	waitNs  atomic.Int64 // total time callers spent inside commit (queueing + write + fsync)
}

func (w *WAL) sync() {
	t0 := time.Now()
	w.f.Sync()
	d := int64(time.Since(t0))
	w.syncNs.Add(d)
	for {
		m := w.maxSync.Load()
		if d <= m || w.maxSync.CompareAndSwap(m, d) {
			return
		}
	}
}

func newWAL(path string, fsync bool) *WAL {
	w := &WAL{fsync: fsync}
	if path != "" {
		f, err := os.Create(path)
		if err != nil {
			panic(err)
		}
		w.f = f
	}
	return w
}

// counts returns records committed and fsyncs performed so far.
func (w *WAL) counts() (writes, fsyncs int64) {
	w.mu.Lock()
	w.gmu.Lock()
	defer w.mu.Unlock()
	defer w.gmu.Unlock()
	return w.writes, w.fsyncs
}

// commit makes rec durable before returning. Callers must not hold a lock
// that other writers need, or group commit cannot batch.
func (w *WAL) commit(rec string) {
	t0 := time.Now()
	defer func() { w.waitNs.Add(int64(time.Since(t0))) }()
	if w.group {
		w.commitGroup(rec)
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.writes++
	w.bytes += int64(len(rec)) + 1
	if w.f != nil && !w.closed.Load() {
		w.f.WriteString(rec + "\n")
		if w.fsync {
			w.sync()
			w.fsyncs++
		}
	}
}

func (w *WAL) commitGroup(rec string) {
	w.gmu.Lock()
	if w.gcond == nil {
		w.gcond = sync.NewCond(&w.gmu)
		w.gen = 1
	}
	w.writes++
	w.bytes += int64(len(rec)) + 1
	w.pending = append(append(w.pending, rec...), '\n')
	my := w.gen
	for w.flushed < my {
		if w.flushing {
			w.gcond.Wait()
			continue
		}
		// become the leader for the open batch
		w.flushing = true
		buf, b := w.pending, w.gen
		w.pending = nil
		w.gen++
		w.gmu.Unlock()
		if w.f != nil && !w.closed.Load() {
			w.f.Write(buf)
			if w.fsync {
				w.sync()
			}
		}
		w.gmu.Lock()
		w.fsyncs++
		w.flushed = b
		w.flushing = false
		w.gcond.Broadcast()
	}
	w.gmu.Unlock()
}

// ---------------------------------------------------------------- effect sink

// Sink is the external system. It is deliberately separate from the progress
// store: an effect and a progress commit are two operations and are never
// atomic with each other. Every effect is "increment resource <wf> by one",
// which is not naturally idempotent. The sink logs every attempt; the oracle
// reads only the sink.
type Sink struct {
	mu         sync.Mutex
	idempotent bool           // honour idempotency keys?
	value      map[string]int // resource state per workflow
	applied    map[string]int // "wf/step" -> times actually applied (ground truth)
	attempts   map[string]int // wf -> attempts, including ones suppressed by a key
	keys       map[string]int // idempotency key -> recorded result
	wal        *WAL
	latency    time.Duration

	// Optional key expiry: a key older than keyTTL ticks of *clock is
	// forgotten. Used only by the retention experiment; 0 = keep forever.
	keyTTL int64
	clock  *int64
	keyAt  map[string]int64
}

// sweepKeys drops expired keys and returns how many remain.
func (s *Sink) sweepKeys() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.keyTTL > 0 {
		for k, t := range s.keyAt {
			if *s.clock-t > s.keyTTL {
				delete(s.keys, k)
				delete(s.keyAt, k)
			}
		}
	}
	return len(s.keys)
}

func (s *Sink) Apply(wf string, step int, key string, tr *Trace) int {
	if s.latency > 0 {
		time.Sleep(s.latency)
	}
	s.mu.Lock()
	s.attempts[wf]++
	if s.idempotent && key != "" {
		if _, ok := s.keys[key]; ok && s.keyTTL > 0 && *s.clock-s.keyAt[key] > s.keyTTL {
			delete(s.keys, key) // expired: the sink no longer remembers this effect
			delete(s.keyAt, key)
		}
		if v, ok := s.keys[key]; ok {
			tr.add("effect_suppressed", wf, step, "idempotency key "+key+" already applied; returning recorded result "+strconv.Itoa(v))
			s.mu.Unlock()
			return v
		}
	}
	s.value[wf]++
	v := s.value[wf]
	sk := wf + "/" + strconv.Itoa(step)
	s.applied[sk]++
	rec := sk + "=" + strconv.Itoa(v)
	if s.idempotent && key != "" {
		// The sink records the key in the same atomic operation as the effect.
		s.keys[key] = v
		if s.keyTTL > 0 {
			s.keyAt[key] = *s.clock
		}
		rec += " key=" + key
	}
	tr.add("effect", wf, step, fmt.Sprintf("applied (time #%d for this step); resource value=%d", s.applied[sk], v))
	s.mu.Unlock()
	s.wal.commit(rec) // the sink acknowledges only after its own record is durable
	return v
}

// ---------------------------------------------------------------- progress store

type Response struct {
	Completed bool
	Value     int // final resource value the engine believes it produced
}

type Store struct {
	mu        sync.Mutex
	responses map[string]Response
	steps     map[string][]int // wf -> result of each committed step
	wal       *WAL

	// Set only for an on-disk store (openStore).
	n     int      // steps per workflow
	path  string   // log file
	order []string // completed workflows, oldest first

	// Periodic checkpoint while running: every ckEvery commits, rewrite the
	// log from the tables, keeping the ckRetain most recent completed
	// workflows (0 = all). Commits hold ckmu shared; a checkpoint holds it
	// exclusively, so it waits for in-flight commits and blocks new ones.
	ckEvery  int64
	ckRetain int
	ckmu     sync.RWMutex
	since    atomic.Int64
	ckBusy   atomic.Bool
	ckCount  int
	ckNs     int64
	ckMaxNs  int64
}

// snapshotLocked rewrites the tables as a compact log image: one record per
// completed workflow (oldest first) and the step records of unfinished ones.
// With retain > 0 it first forgets all but the retain most recent completed
// workflows. Caller holds st.mu.
func (st *Store) snapshotLocked(retain int) []byte {
	order := st.order
	if retain > 0 && len(order) > retain {
		for _, id := range order[:len(order)-retain] {
			delete(st.responses, id)
			delete(st.steps, id)
		}
		order = order[len(order)-retain:]
	}
	var b bytes.Buffer
	seen := map[string]bool{}
	var kept []string
	for _, id := range order {
		if seen[id] {
			continue
		}
		seen[id] = true
		if r, ok := st.responses[id]; ok {
			fmt.Fprintf(&b, "resp %s %d\n", id, r.Value)
			kept = append(kept, id)
		} else if sv := st.steps[id]; st.n > 0 && len(sv) >= st.n {
			fmt.Fprintf(&b, "done %s %d\n", id, sv[len(sv)-1])
			kept = append(kept, id)
		}
	}
	for id, sv := range st.steps {
		if len(sv) < st.n {
			for i, v := range sv {
				fmt.Fprintf(&b, "step %s %d %d\n", id, i, v)
			}
		}
	}
	st.order = kept
	return b.Bytes()
}

func writeAtomically(path string, data []byte, fsync bool) {
	tmp, err := os.Create(path + ".tmp")
	if err != nil {
		panic(err)
	}
	tmp.Write(data)
	if fsync {
		tmp.Sync()
	}
	tmp.Close()
	if err := os.Rename(path+".tmp", path); err != nil {
		panic(err)
	}
}

func (st *Store) maybeCheckpoint() {
	if st.ckEvery <= 0 || st.since.Add(1) < st.ckEvery || !st.ckBusy.CompareAndSwap(false, true) {
		return
	}
	defer st.ckBusy.Store(false)
	t0 := time.Now()
	st.ckmu.Lock() // waits for in-flight commits, blocks new ones
	defer st.ckmu.Unlock()
	st.mu.Lock()
	img := st.snapshotLocked(st.ckRetain)
	st.mu.Unlock()
	writeAtomically(st.path, img, st.wal.fsync)
	nf, err := os.OpenFile(st.path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		panic(err)
	}
	st.wal.f.Close()
	st.wal.f = nf
	st.since.Store(0)
	d := int64(time.Since(t0))
	st.ckCount++
	st.ckNs += d
	if d > st.ckMaxNs {
		st.ckMaxNs = d
	}
}

// openStore opens (or creates) an on-disk progress log and rebuilds the
// in-memory tables by replaying it. A torn final record (no newline) is
// discarded and truncated away.
//
// With compact set, startup also writes a checkpoint: the log is replaced
// (write to a temp file, fsync, atomic rename) by one record per completed
// workflow plus the step records of workflows still in progress. With
// retain > 0 the checkpoint keeps only the retain most recently completed
// workflows and forgets the rest, which bounds the log but means a late
// repeated request for a forgotten workflow looks new.
func openStore(path string, fsync bool, n int, compact bool, retain int) *Store {
	st := &Store{responses: map[string]Response{}, steps: map[string][]int{}, wal: &WAL{fsync: fsync}}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		panic(err)
	}
	var order []string // workflows in order of completion
	good := 0
	for good < len(data) {
		nl := bytes.IndexByte(data[good:], '\n')
		if nl < 0 {
			break
		}
		f := strings.Fields(string(data[good : good+nl]))
		good += nl + 1
		switch {
		case len(f) == 3 && f[0] == "resp":
			v, _ := strconv.Atoi(f[2])
			st.responses[f[1]] = Response{Completed: true, Value: v}
			order = append(order, f[1])
		case len(f) == 4 && f[0] == "step":
			v, _ := strconv.Atoi(f[3])
			st.steps[f[1]] = append(st.steps[f[1]], v)
			if len(st.steps[f[1]]) == n {
				order = append(order, f[1])
			}
		case len(f) == 3 && f[0] == "done": // checkpoint record: all n steps finished, last result v
			v, _ := strconv.Atoi(f[2])
			done := make([]int, n)
			done[n-1] = v
			st.steps[f[1]] = done
			order = append(order, f[1])
		}
	}
	st.n, st.path, st.order = n, path, order
	if compact {
		img := st.snapshotLocked(retain)
		writeAtomically(path, img, fsync)
		good = len(img)
	}
	fh, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		panic(err)
	}
	if err := fh.Truncate(int64(good)); err != nil {
		panic(err)
	}
	if _, err := fh.Seek(int64(good), 0); err != nil {
		panic(err)
	}
	st.wal.f = fh
	return st
}

func (st *Store) GetResponse(id string) (Response, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	r, ok := st.responses[id]
	return r, ok
}

func (st *Store) PutResponse(id string, r Response) {
	st.ckmu.RLock()
	st.mu.Lock()
	st.responses[id] = r
	if st.path != "" {
		st.order = append(st.order, id)
	}
	st.mu.Unlock()
	st.wal.commit("resp " + id + " " + strconv.Itoa(r.Value))
	st.ckmu.RUnlock()
	st.maybeCheckpoint()
}

func (st *Store) Steps(id string) []int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return append([]int(nil), st.steps[id]...)
}

func (st *Store) CommitStep(id string, step, val int) {
	st.ckmu.RLock()
	st.mu.Lock()
	st.steps[id] = append(st.steps[id], val)
	if st.path != "" && st.n > 0 && len(st.steps[id]) == st.n {
		st.order = append(st.order, id)
	}
	st.mu.Unlock()
	st.wal.commit("step " + id + " " + strconv.Itoa(step) + " " + strconv.Itoa(val))
	st.ckmu.RUnlock()
	st.maybeCheckpoint()
}

// CommitStepAt records step `step` only if exactly `step` steps are already
// recorded for id (a compare-and-set on the step count). It returns false,
// recording nothing, if another executor got there first.
func (st *Store) CommitStepAt(id string, step, val int) bool {
	st.ckmu.RLock()
	st.mu.Lock()
	if len(st.steps[id]) != step {
		st.mu.Unlock()
		st.ckmu.RUnlock()
		return false
	}
	st.steps[id] = append(st.steps[id], val)
	if st.path != "" && st.n > 0 && len(st.steps[id]) == st.n {
		st.order = append(st.order, id)
	}
	st.mu.Unlock()
	st.wal.commit("step " + id + " " + strconv.Itoa(step) + " " + strconv.Itoa(val))
	st.ckmu.RUnlock()
	st.maybeCheckpoint()
	return true
}

// ---------------------------------------------------------------- fault injection

// Fault is the fault plan for one logical workflow. Deterministic mode fires
// once at (point, step). Random mode crashes at each fault point with
// probability p using a per-workflow seeded generator, so every execution is
// replayable from (seed, workflow ID) regardless of goroutine interleaving.
type Fault struct {
	point string
	step  int
	fired bool

	rng     *rand.Rand
	p       float64
	crashes int
	max     int
}

func (f *Fault) Hit(point string, step int) bool {
	if f == nil {
		return false
	}
	if f.rng != nil {
		if f.crashes < f.max && f.rng.Float64() < f.p {
			f.crashes++
			return true
		}
		return false
	}
	if !f.fired && f.point == point && f.step == step {
		f.fired = true
		return true
	}
	return false
}

type crashSig struct{ point string }

var errCrash = errors.New("server crashed")
var errLost = errors.New("reply lost")

// ---------------------------------------------------------------- server / engine

// Effector is how the engine reaches the effect sink: directly in the
// in-process simulation, over a socket in the real-process harness.
type Effector interface {
	Apply(wf string, step int, key string, tr *Trace) int
}

// Handler is anything a client can send a request to.
type Handler interface {
	Handle(id string, f *Fault) (Response, error)
}

type Server struct {
	strat Strategy
	n     int // steps per workflow
	store *Store
	sink  *Sink    // set only when the sink lives in this process
	eff   Effector // where effects are sent
	tr    *Trace
	kill  bool // true: a fault sends this OS process SIGKILL; false: simulated crash
}

func newSystem(strat Strategy, n int, dir string, fsync bool, latency time.Duration, trace bool) *Server {
	sp, kp := "", ""
	if dir != "" {
		sp, kp = dir+"/progress.wal", dir+"/sink.wal"
	}
	s := &Server{strat: strat, n: n,
		store: &Store{responses: map[string]Response{}, steps: map[string][]int{}, wal: newWAL(sp, fsync)},
		sink: &Sink{idempotent: strat.usesKeys(), value: map[string]int{}, applied: map[string]int{},
			attempts: map[string]int{}, keys: map[string]int{}, wal: newWAL(kp, fsync), latency: latency},
	}
	s.eff = s.sink
	if trace {
		s.tr = &Trace{}
	}
	return s
}

func (s *Server) at(id string, f *Fault, point string, step int) {
	if f.Hit(point, step) {
		if s.kill {
			s.tr.add("crash", id, step, fmt.Sprintf("%s: server pid %d sends itself SIGKILL", point, os.Getpid()))
			syscall.Kill(os.Getpid(), syscall.SIGKILL)
			select {} // never runs past the kill
		}
		s.tr.add("crash", id, step, point)
		panic(crashSig{point})
	}
}

// Handle runs one request. A simulated crash unwinds the executor, discarding
// all volatile state (the locals of run); only Store and Sink survive.
func (s *Server) Handle(id string, f *Fault) (resp Response, err error) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(crashSig); !ok {
				panic(r)
			}
			s.tr.add("restart", id, -1, "volatile state lost; progress store and sink survive")
			err = errCrash
		}
	}()
	resp = s.run(id, f)
	if f.Hit("reply_lost", -1) {
		s.tr.add("reply_lost", id, -1, fmt.Sprintf("server finished (value=%d) but the reply was dropped", resp.Value))
		return Response{}, errLost
	}
	s.tr.add("reply", id, -1, fmt.Sprintf("completed value=%d", resp.Value))
	return resp, nil
}

func (s *Server) run(id string, f *Fault) Response {
	start, val := 0, 0
	switch {
	case s.strat == Dedup:
		if r, ok := s.store.GetResponse(id); ok {
			s.tr.add("dedup_hit", id, -1, "returning recorded response")
			return r
		}
	case s.strat.tracksSteps():
		done := s.store.Steps(id)
		start = len(done)
		if start > 0 {
			val = done[start-1]
			s.tr.add("resume", id, start, fmt.Sprintf("progress store says steps 0..%d are done", start-1))
		}
	}
	for i := start; i < s.n; i++ {
		key := ""
		if s.strat.usesKeys() {
			key = id + "/" + strconv.Itoa(i)
		}
		if s.strat == CommitFirst {
			s.at(id, f, "before_commit", i)
			s.store.CommitStep(id, i, val+1)
			s.tr.add("commit", id, i, "step recorded BEFORE its effect")
			s.at(id, f, "after_commit", i)
			s.at(id, f, "before_effect", i)
			val = s.eff.Apply(id, i, key, s.tr)
			s.at(id, f, "after_effect", i)
			continue
		}
		s.at(id, f, "before_effect", i)
		val = s.eff.Apply(id, i, key, s.tr)
		s.at(id, f, "after_effect", i)
		s.at(id, f, "before_commit", i)
		if s.strat == StepsIdemCAS {
			if !s.store.CommitStepAt(id, i, val) {
				// Another executor already recorded this step: adopt its
				// progress and continue from there.
				done := s.store.Steps(id)
				s.tr.add("commit_conflict", id, i, fmt.Sprintf("step already recorded by another executor; continuing from step %d", len(done)))
				val = done[len(done)-1]
				i = len(done) - 1
				continue
			}
			s.tr.add("commit", id, i, "step recorded after its effect (conditional)")
		} else if s.strat.tracksSteps() {
			s.store.CommitStep(id, i, val)
			s.tr.add("commit", id, i, "step recorded after its effect")
		}
		s.at(id, f, "after_commit", i)
	}
	resp := Response{Completed: true, Value: val}
	s.at(id, f, "before_complete_commit", -1)
	if s.strat == Dedup {
		s.store.PutResponse(id, resp)
		s.tr.add("commit", id, -1, "response recorded under request ID")
	}
	s.at(id, f, "after_complete_commit", -1)
	return resp
}

// ---------------------------------------------------------------- client

type Outcome struct {
	Replies   []Response
	Attempts  int
	Recovered bool
	Latency   time.Duration
	Recovery  time.Duration // first failure -> completed reply
}

func runClient(s Handler, tr *Trace, id string, f *Fault, dup bool, maxAttempts int) Outcome {
	var o Outcome
	t0 := time.Now()
	var tFail time.Time
	for o.Attempts < maxAttempts {
		o.Attempts++
		tr.add("request", id, -1, "attempt "+strconv.Itoa(o.Attempts))
		r, err := s.Handle(id, f)
		if err == nil {
			o.Replies = append(o.Replies, r)
			o.Recovered = true
			break
		}
		if tFail.IsZero() {
			tFail = time.Now()
		}
	}
	o.Latency = time.Since(t0)
	if o.Recovered && !tFail.IsZero() {
		o.Recovery = time.Since(tFail)
	}
	if dup && o.Recovered {
		tr.add("request", id, -1, "duplicate request with the same ID")
		if r, err := s.Handle(id, nil); err == nil {
			o.Replies = append(o.Replies, r)
		}
	}
	return o
}

// ---------------------------------------------------------------- oracle

// Verdict is computed from the sink's ground truth and the replies the client
// actually received. It never reads the progress store.
type Verdict struct {
	Dup, Missing, Incorrect int
	Recovered               bool
}

func oracle(sink *Sink, id string, n int, o Outcome) Verdict {
	v := Verdict{Recovered: o.Recovered}
	sink.mu.Lock()
	for i := 0; i < n; i++ {
		c := sink.applied[id+"/"+strconv.Itoa(i)]
		if c == 0 {
			v.Missing++
		}
		if c > 1 {
			v.Dup += c - 1
		}
	}
	sink.mu.Unlock()
	for _, r := range o.Replies {
		// A completed reply is incorrect if it reports a value other than the
		// specified one, or claims completion while a required effect is missing.
		if !r.Completed || r.Value != n || v.Missing > 0 {
			v.Incorrect++
		}
	}
	return v
}
