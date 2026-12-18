package caption

type Cue struct {
	Start, End int
}

func (c Cue) Shift(by int) Cue {
	return Cue{c.Start + by, c.End + by}
}

// OverlapMS returns the shared duration in milliseconds of two captions.
// Touching, disjoint or invalid intervals yield zero.
func (c Cue) OverlapMS(other Cue) int {
	if c.End <= c.Start || other.End <= other.Start {
		return 0
	}
	start := c.Start
	if other.Start > start {
		start = other.Start
	}
	end := c.End
	if other.End < end {
		end = other.End
	}
	if end <= start {
		return 0
	}
	return end - start
}
