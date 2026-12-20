package picore

import (
	"fmt"
	"sort"
	"strings"
)

// A point names the same line on both sides of an edit.
type linePoint struct{ old, next int }

// Find an increasing sequence of lines unique on both sides (patience diff).
// Use exact line equality, never a fuzzy match. For very dense inputs keep
// the original contiguous representation instead of growing the index.
func uniqueLineAnchors(a, b []string) []linePoint {
	if len(a) == 0 || len(b) == 0 || len(a)+len(b) > 65536 {
		return nil
	}
	slots := make(map[string]linePoint, len(a))
	for i, s := range a {
		if _, seen := slots[s]; seen {
			slots[s] = linePoint{-1, -1}
		} else {
			slots[s] = linePoint{i, -1}
		}
	}
	for j, s := range b {
		p, ok := slots[s]
		if !ok || p.old < 0 {
			continue
		}
		if p.next >= 0 {
			p.old = -1
		} else {
			p.next = j
		}
		slots[s] = p
	}
	// tails[k] ends the best ordered chain of length k+1. Remember the
	// predecessor at insertion time so later replacements cannot move it.
	var tails []int
	prev := make([]int, len(a))
	for i, s := range a {
		p := slots[s]
		if p.old != i || p.next < 0 {
			continue
		}
		k := sort.Search(len(tails), func(k int) bool { return slots[a[tails[k]]].next >= p.next })
		if k > 0 {
			prev[i] = tails[k-1]
		}
		if k == len(tails) {
			tails = append(tails, i)
		} else {
			tails[k] = i
		}
	}
	points := make([]linePoint, len(tails))
	if len(tails) > 0 {
		i := tails[len(tails)-1]
		for k := len(tails) - 1; k >= 0; k-- {
			points[k] = slots[a[i]]
			i = prev[i]
		}
	}
	return points
}

func fileDiff(b *strings.Builder, v int, n, before, after string) {
	fmt.Fprintf(b, "\n[%d] %s\n", v, n)
	a, z := strings.Split(before, "\n"), strings.Split(after, "\n")
	// Hunk coordinates always reference the original file, including
	// insertions after the last line. Quoting preserves CRs and final LFs.
	first := 0
	for first < min(len(a), len(z)) && a[first] == z[first] {
		first++
	}
	for min(len(a), len(z)) > first && a[len(a)-1] == z[len(z)-1] {
		a = a[:len(a)-1]
		z = z[:len(z)-1]
	}
	a, z = a[first:], z[first:]
	i, j := 0, 0
	for _, p := range uniqueLineAnchors(a, z) {
		writeGap(b, first+i, a[i:p.old], z[j:p.next])
		i, j = p.old+1, p.next+1
	}
	writeGap(b, first+i, a[i:], z[j:])
}

func writeGap(b *strings.Builder, offset int, a, z []string) {
	for len(a) > 0 && len(z) > 0 && a[0] == z[0] {
		a, z = a[1:], z[1:]
		offset++
	}
	for len(a) > 0 && len(z) > 0 && a[len(a)-1] == z[len(z)-1] {
		a, z = a[:len(a)-1], z[:len(z)-1]
	}
	for len(a) > 0 || len(z) > 0 {
		m, n := len(a), len(z)
		if m == n {
			m = 0
			for m < len(a) && a[m] != z[m] {
				m++
			}
			n = m
		}
		if m+n > 0 {
			fmt.Fprintf(b, "@@ line %d @@\n", offset+1)
			for _, s := range a[:m] {
				fmt.Fprintf(b, "- %q\n", s)
			}
			for _, s := range z[:n] {
				fmt.Fprintf(b, "+ %q\n", s)
			}
		}
		a, z = a[m:], z[n:]
		offset += m
		for len(a) > 0 && len(z) > 0 && a[0] == z[0] {
			a, z = a[1:], z[1:]
			offset++
		}
	}
}
