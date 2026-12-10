package main

// Experiments 20-22: workflows taken from real applications, with step
// durations from a production trace.
//
// Each workload below is the request path of a real application, step by
// step, read from its source code or the article that describes it. Each
// step has a kind (what its effect does when repeated) and a key-support
// level (whether its sink can honour an idempotency key). Every step that
// makes a remote call takes a time drawn from the execution times of
// orchestration-triggered functions (Durable Functions orchestrators and
// activities) in the Azure Functions 2019 trace; data/derive_azure2019.py
// builds that distribution from the raw trace.
//
// The executor below follows Server.run in engine.go step for step: the same
// strategies, the same fault points, the same progress Store. What it adds is
// per-step behaviour: different effect kinds, several sinks, local writes that
// share a transaction with the progress record, and per-step durations.

import (
	"encoding/csv"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------------------------------------------------------------- workload model

type StepKind string

const (
	// KLocal writes to the application's own database, the one that also holds
	// the progress record; with step tracking the write and the step record
	// commit in one transaction (the "atomic phases" of the Rocket Rides design).
	KLocal StepKind = "local"
	// KAppend is an external write that is not idempotent: each application is
	// a new visible effect (a charge, an inserted row without a unique key, a
	// $push onto an array, an email).
	KAppend StepKind = "append"
	// KUpsert is an external write keyed by an ID generated earlier in the same
	// workflow (a unique index on post_id, a Redis ZADD). Repeating it with the
	// same ID changes nothing; repeating it with a newly generated ID creates a
	// second entity.
	KUpsert StepKind = "upsert"
	// KGenerate produces a fresh value each time it runs (a unique ID); no effect.
	KGenerate StepKind = "generate"
	// KRead is an external read; no effect.
	KRead StepKind = "read"
)

type KeySupport string

const (
	NoKeys     KeySupport = "none"   // third-party API without idempotency keys
	NativeKeys KeySupport = "native" // third-party API that honours idempotency keys
	AppKeys    KeySupport = "app"    // a database the developer runs: no key as built, but one can be added
)

type WStep struct {
	Name   string
	Kind   StepKind
	Sink   string // remote system; "" for a step with no remote call
	Keys   KeySupport
	IDFrom int // KUpsert: index of the KGenerate step whose value is the entity ID
}

// timed: the step makes a remote call, so it takes time.
func (st WStep) timed() bool { return st.Sink != "" && st.Kind != KLocal }

// effect: the step changes state outside the progress record.
func (st WStep) effect() bool { return st.Kind == KAppend || st.Kind == KUpsert || st.Kind == KLocal }

type Workload struct {
	Name   string
	Source string
	Steps  []WStep
}

// realWorkloads are four request paths from real applications. Where the
// original runs calls concurrently (DeathStarBench), they are run here in the
// order the original waits for them.
var realWorkloads = []Workload{
	{Name: "rocket-rides",
		Source: "ride request in Rocket Rides with Stripe-like idempotency keys (brandur.org/idempotency-keys, 2017; github.com/brandur/rocket-rides-atomic): recovery points started, ride_created, charge_created, finished; the receipt email is a staged job sent by a worker",
		Steps: []WStep{
			{Name: "create ride + audit record", Kind: KLocal},
			{Name: "Stripe charge", Kind: KAppend, Sink: "stripe", Keys: NativeKeys},
			{Name: "save charge ID, stage receipt job", Kind: KLocal},
			{Name: "send receipt email", Kind: KAppend, Sink: "mailgun", Keys: NoKeys},
		}},
	{Name: "money-transfer",
		Source: "Temporal money-transfer template (github.com/temporalio/money-transfer-project-template-go, workflow.go and activity.go): Withdraw and Deposit activities, each passing a reference ID to the bank",
		Steps: []WStep{
			{Name: "withdraw", Kind: KAppend, Sink: "source-bank", Keys: NativeKeys},
			{Name: "deposit", Kind: KAppend, Sink: "target-bank", Keys: NativeKeys},
		}},
	{Name: "compose-post",
		Source: "DeathStarBench social network ComposePost (socialNetwork/src/ComposePostService/ComposePostHandler.h and the services it calls)",
		Steps: []WStep{
			{Name: "unique post ID", Kind: KGenerate, Sink: "unique-id-service"},
			{Name: "shorten URLs (insert)", Kind: KAppend, Sink: "mongo url-shorten", Keys: AppKeys},
			{Name: "look up creator", Kind: KRead, Sink: "user-service"},
			{Name: "store post (unique post_id)", Kind: KUpsert, Sink: "mongo post-storage", IDFrom: 0},
			{Name: "user timeline ($push)", Kind: KAppend, Sink: "mongo user-timeline", Keys: AppKeys},
			{Name: "home timelines (ZADD)", Kind: KUpsert, Sink: "redis home-timeline", IDFrom: 0},
		}},
	{Name: "hotel-reserve",
		Source: "DeathStarBench hotel reservation (hotelReservation/services/frontend/server.go reservationHandler; services/reservation/server.go MakeReservation)",
		Steps: []WStep{
			{Name: "check user", Kind: KRead, Sink: "user-service"},
			{Name: "make reservation (insert)", Kind: KAppend, Sink: "mongo reservation", Keys: AppKeys},
		}},
}

// wlVariant is a strategy plus how widely keys are used: appKeys=false uses
// keys only where the real sink honours them (as built); appKeys=true also
// adds them at databases the developer runs (hardened).
type wlVariant struct {
	label   string
	strat   Strategy
	appKeys bool
	// lockS > 0: a request locks the workflow for lockS seconds of trace time,
	// as Rocket Rides locks its idempotency key (IDEMPOTENCY_KEY_LOCK_TIMEOUT =
	// 90 in api.rb). A request that finds the lock held gets 409 Conflict; a
	// lock whose holder crashed is taken over once it is older than lockS.
	lockS float64
}

var wlVariants = []wlVariant{
	{label: "retry", strat: Retry},
	{label: "dedup", strat: Dedup},
	{label: "steps", strat: Steps},
	{label: "steps-commit-first", strat: CommitFirst},
	{label: "steps-idem-cas", strat: StepsIdemCAS},
	{label: "steps-idem-cas+app-keys", strat: StepsIdemCAS, appKeys: true},
}

// ---------------------------------------------------------------- step durations

// durDist is an empirical duration distribution: milliseconds at quantiles
// 0, 0.001, ..., 1, read from data/azure2019/durations_quantiles.csv.
type durDist struct {
	name string
	q    []float64
}

func loadDurations(col string) *durDist {
	f, err := os.Open("data/azure2019/durations_quantiles.csv")
	must(err)
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	must(err)
	idx := -1
	for i, h := range rows[0] {
		if h == col {
			idx = i
		}
	}
	if idx < 0 {
		panic("durations_quantiles.csv has no column " + col)
	}
	d := &durDist{name: col}
	for _, r := range rows[1:] {
		v, err := strconv.ParseFloat(r[idx], 64)
		must(err)
		d.q = append(d.q, v)
	}
	return d
}

// at returns the duration in milliseconds at quantile u in [0, 1).
func (d *durDist) at(u float64) float64 {
	x := u * float64(len(d.q)-1)
	i := int(x)
	if i >= len(d.q)-1 {
		return d.q[len(d.q)-1]
	}
	return d.q[i] + (x-float64(i))*(d.q[i+1]-d.q[i])
}

func mix64(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	return x ^ x>>31
}

// unit is a deterministic number in [0, 1) for (seed, workflow, step), so a
// workflow gets the same step durations under every strategy.
func unit(seed int64, wf string, step int) float64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d/%s/%d", seed, wf, step)
	return float64(mix64(h.Sum64())>>11) / float64(1<<53)
}

// wlTiming maps (workflow, step) to a duration: a trace draw, capped at capMs,
// multiplied by scale (1 = real time).
type wlTiming struct {
	dist  *durDist
	seed  int64
	scale float64
	capMs float64
}

func (t *wlTiming) traceMs(wf string, i int) float64 {
	if t == nil || t.dist == nil {
		return 0
	}
	ms := t.dist.at(unit(t.seed, wf, i))
	if ms < 1 {
		ms = 1 // the trace reports whole milliseconds; a remote call takes at least about 1 ms
	}
	if t.capMs > 0 && ms > t.capMs {
		ms = t.capMs
	}
	return ms
}

func (t *wlTiming) step(wf string, i int) time.Duration {
	if t == nil {
		return 0
	}
	return time.Duration(t.traceMs(wf, i) * t.scale * float64(time.Millisecond))
}

// ---------------------------------------------------------------- ground truth

// World holds every sink's state, i.e. the ground truth the oracle reads. It
// also stands in for the application database's own tables for KLocal writes.
type World struct {
	mu         sync.Mutex
	applied    map[string]int          // "wf/step" -> times an append or local write was applied
	ids        map[string]map[int]bool // "wf/step" -> entity IDs an upsert wrote
	keys       map[string]int          // "sink:wf/step" -> recorded result
	suppressed int
	next       atomic.Int64 // fresh IDs: generated values, charge IDs, row IDs
}

func newWorld() *World {
	return &World{applied: map[string]int{}, ids: map[string]map[int]bool{}, keys: map[string]int{}}
}

func (w *World) apply(st WStep, wf string, i int, key string, entity int) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if key != "" {
		if v, ok := w.keys[key]; ok {
			w.suppressed++
			return v
		}
	}
	k := wf + "/" + strconv.Itoa(i)
	var v int
	if st.Kind == KUpsert {
		if w.ids[k] == nil {
			w.ids[k] = map[int]bool{}
		}
		w.ids[k][entity] = true
		v = entity
	} else {
		w.applied[k]++
		v = int(w.next.Add(1))
	}
	if key != "" {
		w.keys[key] = v // recorded in the same atomic operation as the effect
	}
	return v
}

// visible is how many times step i's effect is visible: applications for an
// append or local write, distinct entities for an upsert.
func (w *World) visibleLocked(wl *Workload, wf string, i int) int {
	k := wf + "/" + strconv.Itoa(i)
	if wl.Steps[i].Kind == KUpsert {
		return len(w.ids[k])
	}
	return w.applied[k]
}

func (w *World) missing(wl *Workload, wf string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	m := 0
	for i, st := range wl.Steps {
		if st.effect() && w.visibleLocked(wl, wf, i) == 0 {
			m++
		}
	}
	return m
}

// ---------------------------------------------------------------- fault plan

// crashPlan crashes the executor once: at a named (point, step), or, if a
// deadline is set, at the first fault point reached after the deadline. A
// remote call in flight at the deadline still completes at the sink, as a
// request already sent would; the executor dies when the call returns.
type crashPlan struct {
	point    string
	step     int
	deadline time.Time
	fired    atomic.Bool
}

func (c *crashPlan) hit(point string, step int) bool {
	if c == nil || c.fired.Load() {
		return false
	}
	if !c.deadline.IsZero() {
		return time.Now().After(c.deadline) && c.fired.CompareAndSwap(false, true)
	}
	return c.point == point && c.step == step && c.fired.CompareAndSwap(false, true)
}

// ---------------------------------------------------------------- executor

type wlServer struct {
	wl    *Workload
	v     wlVariant
	store *Store
	world *World
	tm    *wlTiming

	lease     time.Duration // the variant's lock timeout at this run's speed
	lmu       sync.Mutex
	locks     map[string]lockRec
	running   map[string]int // executions of a workflow running right now
	maxRun    map[string]int // most executions of a workflow running at once
	owners    atomic.Int64
	conflicts atomic.Int64
}

type lockRec struct {
	owner int64
	at    time.Time
}

var errConflict = errors.New("request in progress (409 Conflict)")

func newWLServer(wl *Workload, v wlVariant, tm *wlTiming, wal *WAL) *wlServer {
	if wal == nil {
		wal = newWAL("", false)
	}
	s := &wlServer{wl: wl, v: v, tm: tm, world: newWorld(),
		store:   &Store{responses: map[string]Response{}, steps: map[string][]int{}, wal: wal},
		locks:   map[string]lockRec{},
		running: map[string]int{}, maxRun: map[string]int{}}
	if v.lockS > 0 {
		scale := 1.0
		if tm != nil {
			scale = tm.scale
		}
		s.lease = time.Duration(v.lockS * 1000 * scale * float64(time.Millisecond))
	}
	return s
}

// acquire takes the workflow's lock, returning 0 if another execution holds
// it and it has not expired.
func (s *wlServer) acquire(id string) int64 {
	s.lmu.Lock()
	defer s.lmu.Unlock()
	if l, ok := s.locks[id]; ok && time.Since(l.at) < s.lease {
		return 0
	}
	o := s.owners.Add(1)
	s.locks[id] = lockRec{o, time.Now()}
	return o
}

func (s *wlServer) release(id string, owner int64) {
	s.lmu.Lock()
	defer s.lmu.Unlock()
	if s.locks[id].owner == owner {
		delete(s.locks, id)
	}
}

func (s *wlServer) enter(id string, d int) {
	s.lmu.Lock()
	defer s.lmu.Unlock()
	s.running[id] += d
	if s.running[id] > s.maxRun[id] {
		s.maxRun[id] = s.running[id]
	}
}

func (s *wlServer) at(c *crashPlan, point string, step int) {
	if c.hit(point, step) {
		panic(crashSig{point})
	}
}

func (s *wlServer) handle(id string, c *crashPlan) (resp Response, err error) {
	var owner int64
	if s.lease > 0 {
		if owner = s.acquire(id); owner == 0 {
			s.conflicts.Add(1)
			return Response{}, errConflict
		}
	}
	s.enter(id, 1)
	defer func() {
		crashed := false
		if r := recover(); r != nil {
			if _, ok := r.(crashSig); !ok {
				panic(r)
			}
			err, crashed = errCrash, true
		}
		s.enter(id, -1)
		if owner != 0 && !crashed {
			s.release(id, owner) // a crashed process cannot release its lock; it expires
		}
	}()
	resp = s.run(id, c)
	if c.hit("reply_lost", -1) {
		return Response{}, errLost
	}
	return resp, nil
}

func (s *wlServer) key(st WStep, id string, i int) string {
	if !s.v.strat.usesKeys() {
		return ""
	}
	if st.Keys == NativeKeys || (s.v.appKeys && st.Keys == AppKeys) {
		return st.Sink + ":" + id + "/" + strconv.Itoa(i)
	}
	return ""
}

// call runs step i's remote call or local computation and returns its result.
// A KLocal step under step tracking is not run here: commit applies it in the
// same transaction as the step record.
func (s *wlServer) call(st WStep, id string, i int, vals []int) int {
	if st.timed() {
		if d := s.tm.step(id, i); d > 0 {
			time.Sleep(d)
		}
	}
	switch st.Kind {
	case KGenerate:
		return int(s.world.next.Add(1))
	case KAppend:
		return s.world.apply(st, id, i, s.key(st, id, i), 0)
	case KUpsert:
		return s.world.apply(st, id, i, "", vals[st.IDFrom])
	case KLocal:
		v := s.world.apply(st, id, i, "", 0)
		s.store.wal.commit("local " + id + " " + strconv.Itoa(i)) // the application database's own durable write
		return v
	}
	return 0 // KRead
}

// commit records step i (conditionally for steps-idem-cas) and, for a local
// step, applies its write in the same transaction: there is no fault point
// between the two.
func (s *wlServer) commit(st WStep, id string, i, v int, local bool) bool {
	if s.v.strat == StepsIdemCAS {
		if !s.store.CommitStepAt(id, i, v) {
			return false
		}
	} else {
		s.store.CommitStep(id, i, v)
	}
	if local {
		s.world.apply(st, id, i, "", 0)
	}
	return true
}

func (s *wlServer) run(id string, c *crashPlan) Response {
	strat := s.v.strat
	n := len(s.wl.Steps)
	var vals []int
	start := 0
	switch {
	case strat == Dedup:
		if r, ok := s.store.GetResponse(id); ok {
			return r
		}
	case strat.tracksSteps():
		vals = s.store.Steps(id)
		start = len(vals)
	}
	for i := start; i < n; i++ {
		st := s.wl.Steps[i]
		localTx := st.Kind == KLocal && strat.tracksSteps()
		if strat == CommitFirst && (st.Kind == KAppend || st.Kind == KUpsert) {
			rec := 0
			if st.Kind == KUpsert {
				rec = vals[st.IDFrom]
			}
			s.at(c, "before_commit", i)
			s.store.CommitStep(id, i, rec)
			s.at(c, "after_commit", i)
			s.at(c, "before_effect", i)
			s.call(st, id, i, vals)
			s.at(c, "after_effect", i)
			vals = append(vals, rec)
			continue
		}
		s.at(c, "before_effect", i)
		v := 0
		if !localTx {
			v = s.call(st, id, i, vals)
		}
		s.at(c, "after_effect", i)
		s.at(c, "before_commit", i)
		if strat.tracksSteps() && !s.commit(st, id, i, v, localTx) {
			// another executor recorded this step first: adopt its progress
			vals = s.store.Steps(id)
			i = len(vals) - 1
			continue
		}
		vals = append(vals, v)
		s.at(c, "after_commit", i)
	}
	resp := Response{Completed: true, Value: n}
	s.at(c, "before_complete_commit", -1)
	if strat == Dedup {
		s.store.PutResponse(id, resp)
	}
	s.at(c, "after_complete_commit", -1)
	return resp
}

// ---------------------------------------------------------------- client and oracle

type wlVerdict struct {
	Dup, Missing, Incorrect int
	DupSteps, MissSteps     []int
	Recovered               bool
}

func (v wlVerdict) bad() bool { return v.Dup+v.Missing+v.Incorrect > 0 || !v.Recovered }

// wlClient sends a request and retries after a crash or lost reply, one
// attempt at a time. A reply is incorrect if, when it arrives, an effect it
// claims is not there.
func wlClient(s *wlServer, id string, c *crashPlan, dup bool, maxAttempts int) (Outcome, int) {
	var o Outcome
	bad := 0
	t0 := time.Now()
	for o.Attempts < maxAttempts {
		o.Attempts++
		r, err := s.handle(id, c)
		if err == nil {
			if !r.Completed || s.world.missing(s.wl, id) > 0 {
				bad++
			}
			o.Replies = append(o.Replies, r)
			o.Recovered = true
			break
		}
	}
	o.Latency = time.Since(t0)
	if dup && o.Recovered {
		if r, err := s.handle(id, nil); err == nil {
			if !r.Completed || s.world.missing(s.wl, id) > 0 {
				bad++
			}
			o.Replies = append(o.Replies, r)
		}
	}
	return o, bad
}

// wlOracle reads only the world (the sinks' ground truth) and the replies.
func wlOracle(w *World, wl *Workload, id string, o Outcome, badReplies int) wlVerdict {
	v := wlVerdict{Recovered: o.Recovered}
	w.mu.Lock()
	for i, st := range wl.Steps {
		if !st.effect() {
			continue
		}
		c := w.visibleLocked(wl, id, i)
		if c == 0 {
			v.Missing++
			v.MissSteps = append(v.MissSteps, i)
		}
		if c > 1 {
			v.Dup += c - 1
			v.DupSteps = append(v.DupSteps, i)
		}
	}
	w.mu.Unlock()
	v.Incorrect = badReplies
	if v.Missing > 0 {
		v.Incorrect = len(o.Replies) // a completed reply with an effect missing is wrong
	}
	return v
}

func stepNames(wl *Workload, idx map[int]bool) string {
	var ks []int
	for i := range idx {
		ks = append(ks, i)
	}
	sort.Ints(ks)
	var names []string
	for _, i := range ks {
		names = append(names, wl.Steps[i].Name)
	}
	if len(names) == 0 {
		return "-"
	}
	return strings.Join(names, "; ")
}

// ---------------------------------------------------------------- experiment 20a
// The experiment 1 failure matrix for each real workflow: one injected
// failure at every fault point of every step, every strategy. No durations;
// the result is deterministic.

func wlMatrix() {
	out, err := os.Create("results/workloads_matrix.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "workload,variant,point,duplicate_effects,missing_effects,incorrect_responses,recovered,duplicated_steps,missing_steps")
	fmt.Println("\nreal workflows: one failure per run at every fault point (experiment 1 matrix); cell = failure points with any violation / all failure points")
	hdr, sep := "| workload | steps |", "|---|---|"
	for _, v := range wlVariants {
		hdr += " " + v.label + " |"
		sep += "---|"
	}
	fmt.Println(hdr + "\n" + sep)
	type exposure struct{ dup, miss map[int]bool }
	expo := map[string]map[string]exposure{}
	for wi := range realWorkloads {
		wl := &realWorkloads[wi]
		n := len(wl.Steps)
		row := fmt.Sprintf("| %s | %d |", wl.Name, n)
		expo[wl.Name] = map[string]exposure{}
		for _, v := range wlVariants {
			bad, total := 0, 0
			ex := exposure{map[int]bool{}, map[int]bool{}}
			for _, p := range matrixPoints(n) {
				s := newWLServer(wl, v, nil, nil)
				var c *crashPlan
				if p.name != "none" && p.name != "dup_request" {
					c = &crashPlan{point: p.name, step: p.step}
				}
				o, br := wlClient(s, "wf", c, p.name == "dup_request", 10)
				vd := wlOracle(s.world, wl, "wf", o, br)
				total++
				if vd.bad() {
					bad++
				}
				ds, ms := map[int]bool{}, map[int]bool{}
				for _, i := range vd.DupSteps {
					ds[i], ex.dup[i] = true, true
				}
				for _, i := range vd.MissSteps {
					ms[i], ex.miss[i] = true, true
				}
				fmt.Fprintf(out, "%s,%s,%s,%d,%d,%d,%v,%q,%q\n", wl.Name, v.label, p, vd.Dup, vd.Missing, vd.Incorrect, vd.Recovered, stepNames(wl, ds), stepNames(wl, ms))
			}
			expo[wl.Name][v.label] = ex
			cell := fmt.Sprintf("%d/%d", bad, total)
			if bad > 0 {
				cell = "**" + cell + "**"
			}
			row += " " + cell + " |"
		}
		fmt.Println(row)
	}
	fmt.Println("\nwhich steps' effects are duplicated (D) or lost (M) at some failure point")
	fmt.Println("| workload | strategy | duplicated | lost |\n|---|---|---|---|")
	for wi := range realWorkloads {
		wl := &realWorkloads[wi]
		for _, v := range wlVariants {
			ex := expo[wl.Name][v.label]
			fmt.Printf("| %s | %s | %s | %s |\n", wl.Name, v.label, stepNames(wl, ex.dup), stepNames(wl, ex.miss))
		}
	}
}

// ---------------------------------------------------------------- experiment 20b
// One crash per workflow at a uniformly random time during its execution,
// with trace step durations. The fraction of crashes that cause a violation
// is compared with the fraction of the workflow's time spent in steps whose
// interruption the strategy cannot repair.

// vulnerable reports whether a crash during step i's remote call leads to a
// violation under variant v, assuming the call completes at the sink.
func vulnerable(wl *Workload, v wlVariant, i int) bool {
	st := wl.Steps[i]
	switch v.strat {
	case Retry, Dedup:
		// the retry re-runs everything: every effect so far repeats, and
		// upserts repeat under a newly generated ID
		for j := 0; j <= i; j++ {
			if wl.Steps[j].effect() {
				return true
			}
		}
		return false
	case CommitFirst:
		return false // recorded before the call, and the call completes
	default:
		if st.Kind != KAppend {
			return false
		}
		return !(v.strat.usesKeys() && (st.Keys == NativeKeys || (v.appKeys && st.Keys == AppKeys)))
	}
}

func wlCrash() {
	const N = 10000
	const capMs = 230000.0
	out, err := os.Create("results/workloads_crash.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "durations,workload,variant,workflows,duplicate_effects,missing_effects,incorrect_responses,unrecovered,wf_with_violation,predicted_fraction,measured_fraction")
	fmt.Printf("\nreal workflows, one crash per workflow at a uniformly random time on its timeline; step durations from the Azure Functions 2019 trace (at least 1 ms, at most %.0f s); %d workflows per cell\n", capMs/1000, N)
	fmt.Println("The timeline is the workflow's remote calls back to back; local work takes no time on it. The executor crashes when the call in flight at the crash time returns, after the sink has applied it.")
	fmt.Println("cell = fraction of crashes that caused a violation (predicted: fraction of the timeline spent in calls the strategy cannot repair)")
	for _, col := range []string{"orchestration_ms", "all_ms"} {
		dist := loadDurations(col)
		tm := &wlTiming{dist: dist, seed: 1, scale: 1, capMs: capMs}
		fmt.Printf("\ndurations: %s\n", col)
		hdr, sep := "| workload |", "|---|"
		for _, v := range wlVariants {
			hdr += " " + v.label + " |"
			sep += "---|"
		}
		fmt.Println(hdr + "\n" + sep)
		for wi := range realWorkloads {
			wl := &realWorkloads[wi]
			var cells []string
			for _, v := range wlVariants {
				s := newWLServer(wl, v, nil, nil) // no sleeping: time exists only on the timeline
				var d, m, ic, u, viol int
				pred := 0.0
				for k := 0; k < N; k++ {
					id := fmt.Sprintf("wf%d", k)
					var total, vul float64
					for i, st := range wl.Steps {
						if st.timed() {
							ms := tm.traceMs(id, i)
							total += ms
							if vulnerable(wl, v, i) {
								vul += ms
							}
						}
					}
					pred += vul / total
					at, step := unit(1000, id, -1)*total, -1
					for i, st := range wl.Steps {
						if st.timed() {
							step = i
							if at -= tm.traceMs(id, i); at < 0 {
								break
							}
						}
					}
					o, br := wlClient(s, id, &crashPlan{point: "after_effect", step: step}, false, 10)
					vd := wlOracle(s.world, wl, id, o, br)
					d, m, ic = d+vd.Dup, m+vd.Missing, ic+vd.Incorrect
					if !vd.Recovered {
						u++
					}
					if vd.bad() {
						viol++
					}
				}
				pred /= N
				meas := float64(viol) / N
				fmt.Fprintf(out, "%s,%s,%s,%d,%d,%d,%d,%d,%d,%.4f,%.4f\n", col, wl.Name, v.label, N, d, m, ic, u, viol, pred, meas)
				cells = append(cells, fmt.Sprintf("%.1f%% (%.1f%%)", 100*meas, 100*pred))
			}
			fmt.Printf("| %s | %s |\n", wl.Name, strings.Join(cells, " | "))
		}
	}
}

// ---------------------------------------------------------------- experiment 21
// Client timeouts with trace durations. The client re-sends a request that
// has not been answered within the timeout, without cancelling the first
// execution, so a slow workflow ends up with overlapping executions
// (experiment 19), here caused only by the durations in the trace.

var wlTimeoutVariants = []wlVariant{
	{label: "retry", strat: Retry},
	{label: "dedup", strat: Dedup},
	{label: "steps", strat: Steps},
	{label: "steps-idem-cas", strat: StepsIdemCAS},
	{label: "steps-idem+app-keys", strat: StepsIdem, appKeys: true},
	{label: "steps-idem-cas+app-keys", strat: StepsIdemCAS, appKeys: true},
	{label: "steps-idem-cas+lock90", strat: StepsIdemCAS, lockS: 90},
}

// timeoutClient sends the request, re-sends it each time tau passes without a
// reply (at most maxSends requests), takes the first reply, and returns after
// every execution has finished. It reports whether that reply was incorrect
// when it arrived. A 409 Conflict is not a reply: the client keeps waiting.
func timeoutClient(s *wlServer, id string, tau time.Duration, maxSends int) (sends int, badReply bool) {
	type res struct {
		r   Response
		bad bool
	}
	ch := make(chan res, maxSends)
	var wg sync.WaitGroup
	send := func() {
		sends++
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := s.handle(id, nil)
			if err == nil {
				ch <- res{r, !r.Completed || s.world.missing(s.wl, id) > 0}
			}
		}()
	}
	send()
	timer := time.NewTimer(tau)
	for {
		select {
		case x := <-ch:
			timer.Stop()
			wg.Wait()
			return sends, x.bad
		case <-timer.C:
			if sends < maxSends {
				send()
				timer.Reset(tau)
			}
		}
	}
}

func wlTimeout() {
	const N, maxSends = 2000, 3
	const scale, capMs = 1.0 / 20, 230000.0
	gap := time.Millisecond             // between workflow arrivals, real time
	timeouts := []float64{1, 5, 29, 60} // seconds of trace time
	dist := loadDurations("orchestration_ms")
	out, err := os.Create("results/workloads_timeout.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "workload,timeout_s,variant,workflows,predicted_resent,resent,overlapping,conflicts_409,duplicate_effects,missing_effects,incorrect_responses,wf_with_violation,wf_with_progress_overrun")
	fmt.Printf("\nclient timeouts: the client re-sends after each timeout without cancelling (at most %d requests); step durations from the trace (orchestration functions, at least 1 ms, at most %.0f s), at 1/%.0f speed; workflows arrive %v apart; no crashes; %d workflows per cell\n", maxSends, capMs/1000, 1/scale, gap, N)
	fmt.Println("cell = workflows with any violation / workflows that had two or more executions running at once (workflows whose progress record overran)")
	hdr, sep := "| workload | timeout | re-sent (predicted) |", "|---|---|---|"
	for _, v := range wlTimeoutVariants {
		hdr += " " + v.label + " |"
		sep += "---|"
	}
	fmt.Println(hdr + "\n" + sep)
	for wi := range realWorkloads {
		wl := &realWorkloads[wi]
		n := len(wl.Steps)
		tm := &wlTiming{dist: dist, seed: 2, scale: scale, capMs: capMs}
		for _, ts := range timeouts {
			tau := time.Duration(ts * 1000 * scale * float64(time.Millisecond))
			pred := 0
			for k := 0; k < N; k++ {
				id := fmt.Sprintf("wf%d", k)
				total := 0.0
				for i, st := range wl.Steps {
					if st.timed() {
						total += tm.traceMs(id, i)
					}
				}
				if total > ts*1000 {
					pred++
				}
			}
			cells := make([]string, len(wlTimeoutVariants))
			resent := make([]int, len(wlTimeoutVariants))
			var wg sync.WaitGroup
			for vi, v := range wlTimeoutVariants {
				wg.Add(1)
				go func(vi int, v wlVariant) {
					defer wg.Done()
					s := newWLServer(wl, v, tm, nil)
					sends := make([]int, N)
					bads := make([]bool, N)
					var cwg sync.WaitGroup
					t0 := time.Now()
					for k := 0; k < N; k++ {
						time.Sleep(time.Until(t0.Add(time.Duration(k) * gap)))
						cwg.Add(1)
						go func(k int) {
							defer cwg.Done()
							sends[k], bads[k] = timeoutClient(s, fmt.Sprintf("wf%d", k), tau, maxSends)
						}(k)
					}
					cwg.Wait()
					var rs, ov, d, m, ic, viol, over int
					for k := 0; k < N; k++ {
						id := fmt.Sprintf("wf%d", k)
						br := 0
						if bads[k] {
							br = 1
						}
						vd := wlOracle(s.world, wl, id, Outcome{Replies: []Response{{Completed: true}}, Recovered: true}, br)
						if sends[k] > 1 {
							rs++
						}
						if s.maxRun[id] > 1 {
							ov++
						}
						d, m, ic = d+vd.Dup, m+vd.Missing, ic+vd.Incorrect
						if vd.bad() {
							viol++
						}
						if len(s.store.Steps(id)) > n {
							over++
						}
					}
					resent[vi] = rs
					fmt.Fprintf(out, "%s,%.0f,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d\n", wl.Name, ts, v.label, N, pred, rs, ov, s.conflicts.Load(), d, m, ic, viol, over)
					cells[vi] = fmt.Sprintf("%d/%d", viol, ov)
					if over > 0 {
						cells[vi] += fmt.Sprintf(" (%d)", over)
					}
				}(vi, v)
			}
			wg.Wait()
			fmt.Printf("| %s | %.0f s | %d (%d) | %s |\n", wl.Name, ts, resent[0], pred, strings.Join(cells, " | "))
		}
	}
}

// ---------------------------------------------------------------- experiment 22
// What step tracking costs when steps take as long as they do in the trace.
// Real time, fsync on, group commit; every strategy runs the same workflows
// with the same step durations, so the overhead is measured per workflow.

func wlCost() {
	const C, perRound, rounds = 32, 100, 4
	const capMs = 2000.0
	variants := []wlVariant{{label: "retry", strat: Retry}, {label: "dedup", strat: Dedup}, {label: "steps", strat: Steps}, {label: "steps-idem-cas", strat: StepsIdemCAS}}
	dist := loadDurations("orchestration_ms")
	out, err := os.Create("results/workloads_cost.csv")
	must(err)
	defer out.Close()
	fmt.Fprintln(out, "workload,variant,round,workflow,latency_us")
	sum, err := os.Create("results/workloads_cost_summary.csv")
	must(err)
	defer sum.Close()
	fmt.Fprintln(sum, "workload,variant,workflows,median_latency_ms,median_added_ms,p90_added_ms,median_added_pct,p90_added_pct,durable_writes_per_wf,fsyncs_per_wf,mean_fsync_ms")
	fmt.Printf("\ncost with trace step durations (orchestration functions, capped at %.0f s), real time, fsync on, group commit; %d workflows in flight; %d rounds x %d workflows per strategy, strategies interleaved; added = latency minus the same workflow's latency under retry\n", capMs/1000, C, rounds, perRound)
	fmt.Println("| workload | strategy | median latency ms | median added ms | p90 added ms | median added % | p90 added % | durable writes per workflow | mean fsync ms |\n|---|---|---|---|---|---|---|---|---|")
	for wi := range realWorkloads {
		wl := &realWorkloads[wi]
		tm := &wlTiming{dist: dist, seed: 3, scale: 1, capMs: capMs}
		lat := map[string]map[string]time.Duration{}
		writes := map[string]int64{}
		fsyncs := map[string]int64{}
		syncNs := map[string]int64{}
		for _, v := range variants {
			lat[v.label] = map[string]time.Duration{}
		}
		for r := 0; r < rounds; r++ {
			for j := range variants {
				v := variants[(j+r)%len(variants)]
				dir, err := os.MkdirTemp("", "wfft-cost")
				must(err)
				wal := newWAL(dir+"/progress.wal", true)
				wal.group = true
				s := newWLServer(wl, v, tm, wal)
				sem := make(chan struct{}, C)
				var mu sync.Mutex
				var wg sync.WaitGroup
				for k := 0; k < perRound; k++ {
					id := fmt.Sprintf("r%d-wf%d", r, k)
					sem <- struct{}{}
					wg.Add(1)
					go func(id string) {
						defer wg.Done()
						defer func() { <-sem }()
						o, _ := wlClient(s, id, nil, false, 1)
						mu.Lock()
						lat[v.label][id] = o.Latency
						mu.Unlock()
					}(id)
				}
				wg.Wait()
				w, f := wal.counts()
				writes[v.label] += w
				fsyncs[v.label] += f
				syncNs[v.label] += wal.syncNs.Load()
				wal.f.Close()
				os.RemoveAll(dir)
			}
		}
		base := lat["retry"]
		for _, v := range variants {
			var ls, add, rel []float64
			for id, l := range lat[v.label] {
				ls = append(ls, float64(l)/1e6)
				a := float64(l-base[id]) / 1e6
				add = append(add, a)
				rel = append(rel, 100*a/(float64(base[id])/1e6))
				fmt.Fprintf(out, "%s,%s,%s,%s,%d\n", wl.Name, v.label, strings.Split(id, "-")[0], id, l.Microseconds())
			}
			sort.Float64s(ls)
			sort.Float64s(add)
			sort.Float64s(rel)
			q := func(x []float64, p float64) float64 { return x[int(p*float64(len(x)-1))] }
			nwf := float64(rounds * perRound)
			mf := 0.0
			if fsyncs[v.label] > 0 {
				mf = float64(syncNs[v.label]) / float64(fsyncs[v.label]) / 1e6
			}
			fmt.Fprintf(sum, "%s,%s,%d,%.1f,%.2f,%.2f,%.2f,%.2f,%.2f,%.2f,%.2f\n", wl.Name, v.label, len(ls), q(ls, 0.5), q(add, 0.5), q(add, 0.9), q(rel, 0.5), q(rel, 0.9), float64(writes[v.label])/nwf, float64(fsyncs[v.label])/nwf, mf)
			fmt.Printf("| %s | %s | %.0f | %.1f | %.1f | %.1f%% | %.1f%% | %.1f | %.1f |\n", wl.Name, v.label, q(ls, 0.5), q(add, 0.5), q(add, 0.9), q(rel, 0.5), q(rel, 0.9), float64(writes[v.label])/nwf, mf)
		}
	}
}
