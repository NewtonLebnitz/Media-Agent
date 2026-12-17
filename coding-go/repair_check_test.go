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

func TestRepairContracts(t *testing.T) {
	for _, tc := range []struct{ goal, src, first, other string }{
		{"deadline", string(publicSample()[1]), "ms", "(ms - 0)"},
		{"frame-index", "package frame\nfunc Frame(ms int) int {return ms / 1000 * 25}", "ms / 40", "ms / (1000 / 25)"},
		{clip, "package c\nfunc Active(start, end, t int) bool {return start <= t && t <= end}", "start <= t && t < end", "end > t && t >= start"},
		{overlap, "package o\nfunc Overlaps(a,b,c,d int) bool {return a <= d && c <= b}", "a < b && c < d && a < d && c < b", "a < d && c < b && b > a && d > c"},
	} {
		t.Run(tc.goal, func(t *testing.T) {
			for _, expr := range []string{tc.first, tc.other} {
				v, e := judge(bg, tc.goal, []byte(tc.src), expr)
				must(t, e)
				expect(t, v.Status == "accepted" && v.Checked == len(publicCases(tc.goal))+challengeSize(tc.goal))
				pos, e := parseTarget(tc.goal, []byte(tc.src))
				must(t, e)
				dst, _, e := replacement(tc.goal, []byte(tc.src), pos, expr)
				must(t, e)
				_, _, e = baseline(bg, tc.goal, dst)
				expect(t, errors.Is(e, noDefect))
			}
		})
	}
}
func TestRepairNegative(t *testing.T) {
	src := publicSample()[1]
	for _, expr := range []string{"", " ms", "ms /* extra */", "ms; panic(1)", "ms\n", "ms }\nfunc extra(){", "ms + missing", "ms + (1 / 0)", "ms == ms", "ms >> 1", "int(ms)", "ms[0]", "ms + 012", "ms + 0x0", "ms * 1.0", "(ms\x00)", "ms / 1000 * 1000", "ms + 9223372036854775808", "((((((((((((((((((ms))))))))))))))))))"} {
		if _, err := judge(bg, "deadline", src, expr); err == nil {
			t.Errorf("accepted unsupported expression %q", expr)
		}
	}
	for _, bad := range []string{"package p", "package p; func deadline(ms int) int", "package p;func deadline(ms int)(n int){return ms}", "package p;func deadline(ms int) int{return foo(ms)}", "package p;func deadline(ms int) int{return ms};var a int", "package p;import _ \"os\"; func deadline(ms int)int{return ms}", "//go:build never\npackage p;func deadline(ms int)int{return ms}"} {
		_, err := parseTarget("deadline", []byte(bad))
		expect(t, err != nil)
	}
	// This passes all 3,000 positive short cases in the earlier review.
	v, err := judge(bg, "deadline", src, "ms % 3001")
	must(t, err)
	expect(t, v.Status == "final-failure" && v.Feedback == (mismatch{}))
	for _, expr := range []string{"ms + 1 - 1", "ms * 25 / 25", "ms / (ms - ms)"} {
		_, err := judge(bg, "deadline", src, expr)
		expect(t, errors.Is(err, errArithmetic))
	}
}

func TestRepairArithmetic(t *testing.T) {
	src := []byte("package c;func Active(start,end,t int)bool{return t == 0 || start / t < end}")
	a, e := parseTarget(clip, src)
	must(t, e)
	n, e := a.run(inputs{1, 2, 0})
	must(t, e)
	expect(t, n == 1)
	a, e = parseTarget(clip, []byte("package c;func Active(start,end,t int)bool{return t != 0 && start / t < end}"))
	must(t, e)
	n, e = a.run(inputs{1, 2, 0})
	must(t, e)
	expect(t, n == 0)
	for _, expr := range []string{"t == 0 || panic(1)", "t == 0 || t"} {
		_, e = parseTarget(clip, []byte("package c;func Active(start,end,t int)bool{return "+expr+"}"))
		expect(t, e != nil)
	}
	for _, x := range []int64{0, 1, 9, 499, 1500, 3000, 2000000001} {
		for _, expr := range []struct {
			text string
			want int64
		}{
			{"(0-ms)/40", -x / 40}, {"(0-ms)%40", -x % 40}, {"ms*25/1000", x * 25 / 1000}, {"ms-(ms-9)", x - (x - 9)},
		} {
			p, e := parseTarget("deadline", []byte("package d;func deadline(ms int)int{return "+expr.text+"}"))
			must(t, e)
			have, e := p.run(inputs{x})
			must(t, e)
			expect(t, have == expr.want)
		}
	}
}
