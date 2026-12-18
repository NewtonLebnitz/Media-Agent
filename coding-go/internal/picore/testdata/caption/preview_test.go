package caption

import "testing"

func TestOverlap(t *testing.T) {
	if got := (Cue{0, 500}).OverlapMS(Cue{300, 900}); got != 200 {
		t.Fatalf("overlap=%d", got)
	}
	if got := (Cue{0, 0}).OverlapMS(Cue{0, 500}); got != 0 {
		t.Fatalf("invalid overlap=%d", got)
	}
}

func TestPreview(t *testing.T) {
	a, b, ok := Preview(Cue{400, 800}, 250, 1000)
	if !ok || a != 650 || b != 1000 {
		t.Fatalf("unexpected preview: %v %v %v", a, b, ok)
	}
}
