package caption

import "testing"

func TestIndependentFrames(t *testing.T) {
	for ms := -2; ms <= 6001; ms++ {
		for _, fps := range []int{-1, 0, 1, 23, 24, 25, 30, 60, 120} {
			want := 0
			if ms > 0 && fps > 0 {
				want = int(int64(ms) * int64(fps) / 1000)
			}
			if got := Frames(ms, fps); got != want {
				t.Fatalf("frames(%d,%d) got %d want %d", ms, fps, got, want)
			}
		}
	}
}

func TestIndependentOverlap(t *testing.T) {
	for a := -3; a <= 5; a++ {
		for b := -3; b <= 5; b++ {
			for c := -3; c <= 5; c++ {
				for d := -3; d <= 5; d++ {
					want := 0
					for tick := -3; tick < 5; tick++ {
						if a <= tick && tick < b && c <= tick && tick < d {
							want++
						}
					}
					first, second := Cue{a, b}, Cue{c, d}
					if got := first.OverlapMS(second); got != want {
						t.Fatalf("overlap %v %v got %d want %d", first, second, got, want)
					}
				}
			}
		}
	}
}

func TestIndependentPreview(t *testing.T) {
	a, b, ok := Preview(Cue{350, 2390}, -500, 1800)
	if a != 0 || b != 1800 || !ok {
		t.Fatal(a, b, ok)
	}
	if (Cue{0, 500}).OverlapMS(Cue{300, 900}) != 200 {
		t.Fatal("usage example")
	}
}
