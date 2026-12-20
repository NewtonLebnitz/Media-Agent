package picore

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStateReaderWindows(t *testing.T) {
	for _, tc := range []string{"release", "held"} {
		t.Run(tc, func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), "session.json")
			if e := persist(dst, "original"); e != nil {
				t.Fatal(e)
			}
			reader, e := os.Open(dst)
			if e != nil {
				t.Fatal(e)
			}
			defer reader.Close()
			// Prove this handle actually prevents replacement before exercising save.
			probe := dst + ".probe"
			if e = os.WriteFile(probe, []byte("probe"), 0600); e != nil {
				t.Fatal(e)
			}
			if os.Rename(probe, dst) == nil {
				t.Fatal("no blocking reader")
			}
			want := "original"
			if tc == "release" {
				closed := make(chan error, 1)
				time.AfterFunc(35*time.Millisecond, func() { closed <- reader.Close() })
				e = persist(dst, "updated")
				if ce := <-closed; ce != nil || e != nil {
					t.Fatal(e, ce)
				}
				want = "updated"
			} else {
				if e = persist(dst, "updated"); e == nil {
					t.Fatal("overwrote held state")
				}
				if e = reader.Close(); e != nil {
					t.Fatal(e)
				}
			}
			var got string
			if e = loadState(dst, &got); e != nil || got != want {
				t.Fatal(e, got, want)
			}
		})
	}
}
