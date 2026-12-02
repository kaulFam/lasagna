package daemon

import (
	"testing"
	"time"
)

// Every run counts: a box that ran twice and stopped is charged for both
// runs, up to when each was last seen running.
func TestMeterRunCountsEveryRun(t *testing.T) {
	var rec boxMeter
	t0 := time.Unix(1_000_000, 0)
	h := time.Hour
	// First run: started at t0, seen at +1h, then seen stopped at +2h.
	meterRun(&rec, true, t0, t0.Add(30*time.Minute))
	meterRun(&rec, true, t0, t0.Add(h))
	meterRun(&rec, false, time.Time{}, t0.Add(2*h))
	if got := runHours(rec, false, t0.Add(2*h)); got != 1 {
		t.Fatalf("after one run: %v hours, want 1", got)
	}
	// Second run started at +3h, still running at +3h30m.
	meterRun(&rec, true, t0.Add(3*h), t0.Add(3*h+30*time.Minute))
	if got := runHours(rec, true, t0.Add(3*h+30*time.Minute)); got != 1.5 {
		t.Fatalf("mid second run: %v hours, want 1.5", got)
	}
	// A third run began without the second being seen stopped: the second
	// closes at its last sighting.
	meterRun(&rec, true, t0.Add(5*h), t0.Add(5*h))
	if got := runHours(rec, true, t0.Add(5*h)); got != 1.5 {
		t.Fatalf("at the third run's start: %v hours, want 1.5", got)
	}
}
