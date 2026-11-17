package main

import (
	"math/rand"
	"testing"
)

func run1(st Strategy, pt string, step int, dup bool) Verdict {
	s := newSystem(st, 3, "", false, 0, false)
	var f *Fault
	if pt != "" {
		f = &Fault{point: pt, step: step}
	}
	o := runClient(s, "wf", f, dup, 10)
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
		return oracle(s.sink, "wf", 6, runClient(s, "wf", f, false, 100))
	}
	a, b := once(), once()
	if a != b {
		t.Fatalf("not deterministic: %+v vs %+v", a, b)
	}
}
