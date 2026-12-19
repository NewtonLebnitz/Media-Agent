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
		{"prior near miss", launchWSL, []reading{{2214, 3546}}, true, 3},
		{"short dip", launchWSL, []reading{high, high, {2024, 4000}, high}, true, 6},
		{"ram pressure", launchWSL, []reading{{1800, 4000}}, false, 11},
		{"low commit", launchWSL, []reading{{4000, 3100}}, false, 11},
		{"low physical despite commit", launchWSL, []reading{{2163, 3949}}, false, 11},
		{"cold floor", launchWSL, []reading{{launchWSL.ram, launchWSL.commit}}, true, 3},
		{"no counters", launchWSL, []reading{{0, 0}}, false, 1},
		{"setup recovered", prepareGo, []reading{{600, 1650}, {1000, 2000}}, true, 4},
		{"setup sustained", prepareGo, []reading{{1000, 1500}}, false, 41},
		{"warm worker", runGo, []reading{{820, 1670}}, true, 1},
		{"command dipped", runGo, []reading{{819, 3000}}, false, 11},
		{"command low commit", runGo, []reading{{1000, 1669}}, false, 11},
		{"emergency during wait", prepareGo, []reading{high, {409, 4000}}, false, 2},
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
	err := launchWSL.wait(ctx, func() (uint64, uint64) { cancel(); return 3000, 5000 }, time.Second)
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
