//go:build linux

package main

import (
	"context"
	"errors"
	"testing"
)

func TestRepairGate(t *testing.T) {
	src := publicSample()[1]
	for _, tc := range []struct {
		name, expr string
		cancel     bool
		outcome    string
	}{
		{"equivalent", "ms + 0", false, "accepted"},
		{"plausible", "(ms + 999) / 1000 * 1000", false, "public-failure"},
		{"cancel", "ms", true, "cancelled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithCancel(bg)
			defer stop()
			if tc.cancel {
				stop()
			}
			r, err := judge(ctx, "deadline", src, tc.expr)
			if tc.cancel {
				expect(t, errors.Is(err, context.Canceled))
				return
			}
			must(t, err)
			expect(t, r.Status == tc.outcome && r.Baseline.Want != r.Baseline.Got)
			if r.Status == "accepted" {
				expect(t, len(r.Seed) == 32 && r.After != digest(src) && r.Checked > 3000)
			}
			if r.Status == "public-failure" {
				expect(t, r.Feedback.Want != r.Feedback.Got && r.Seed == "")
			}
		})
	}
}
