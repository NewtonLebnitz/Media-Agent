package picore

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMemoryAdmission(t *testing.T) {
	type reading struct{ ram, commit uint64 }
	high := reading{3000, 5000}
	for _, tc := range []struct {
		name    string
		gate    memoryPhase
		samples []reading
		allow   bool
		calls   int
	}{

		{"ordinary", runGo, []reading{{2026, 3526}}, true, 1},
		{"recovered", runGo, []reading{{910, 2000}, high}, true, 2},
		{"no counters", runGo, []reading{{0, 0}}, false, 1},
		{"boundary", runGo, []reading{{runGo.ram, runGo.commit}}, true, 1},
		{"low RAM", runGo, []reading{{runGo.ram - 1, 4000}}, false, 11},
		{"low commit", runGo, []reading{{2000, runGo.commit - 1}}, false, 11},
		{"emergency", runGo, []reading{{600, 1300}, {409, 4000}}, false, 2},
		{"critical commit", runGo, []reading{{1800, 1199}}, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			err := tc.gate.wait(context.Background(), func() (uint64, uint64) {
				r := tc.samples[min(calls, len(tc.samples)-1)]
				calls++
				return r.ram, r.commit
			}, time.Nanosecond)
			if (err == nil) != tc.allow || calls != tc.calls || err != nil && !errors.Is(err, errPressure) {
				t.Fatal(calls, err)
			}
		})
	}
	if unsafePressure(410, 1200) || !unsafePressure(409, 5000) || !unsafePressure(5000, 1199) {
		t.Fatal("emergency boundary")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := runGo.wait(ctx, func() (uint64, uint64) { cancel(); return 3000, 5000 }, time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestMemoryDenialStopsTaskRestarts(t *testing.T) {
	w, _, _ := fixture(t)
	n := 0
	r := &stubRunner{fn: func(_ context.Context, _ files, _ string) (Check, error) {
		n++
		if n == 2 {
			return Check{}, errPressure
		}
		return Check{Output: "test", Pass: true}, nil
	}}
	w.runner = r
	ctx := context.Background()
	if _, err := w.check(ctx, w.View, fullTest); err != nil || w.Tested == "" || r.closed {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := w.check(ctx, w.View, fullTest); !errors.Is(err, errPressure) || w.Tested != "" || w.Checks[len(w.Checks)-1].Status != "unverified" {
			t.Fatal(err)
		}
	}
	if !r.closed || n != 2 || w.runner != nil {
		t.Fatal("restarted or leaked worker")
	}
	w.endCommands()
	if w.runnerBlocked != nil {
		t.Fatal("next task should be eligible")
	}
}
