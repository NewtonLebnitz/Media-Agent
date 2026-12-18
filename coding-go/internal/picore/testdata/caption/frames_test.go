package caption

import "testing"

func TestFrames(t *testing.T) {
	cases := []struct{ ms, fps, want int }{
		{1750, 24, 42}, // fractional second, rounds down from 42.0
		{1750, 25, 43}, // 43.75 rounds down
		{500, 24, 12},  // subsecond
		{999, 1, 0},    // under one frame rounds down to 0
		{0, 24, 0},     // invalid: non-positive duration
		{-100, 24, 0},  // invalid: negative duration
		{1000, 0, 0},   // invalid: zero fps
		{1000, -1, 0},  // invalid: negative fps
	}
	for _, c := range cases {
		if got := Frames(c.ms, c.fps); got != c.want {
			t.Errorf("Frames(%d, %d) = %d, want %d", c.ms, c.fps, got, c.want)
		}
	}
}
