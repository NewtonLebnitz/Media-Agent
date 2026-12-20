package picore

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"testing"
)

func TestRetireNativeJob(t *testing.T) {
	for _, mode := range []string{"released", "locked", "foreign", "other", "outside"} {
		t.Run(mode, func(t *testing.T) {
			parent := t.TempDir()
			job, e := os.MkdirTemp(parent, "native-")
			if e != nil {
				t.Fatal(e)
			}
			st, e := os.Lstat(job)
			if e != nil {
				t.Fatal(e)
			}
			if mode == "foreign" {
				if e = os.WriteFile(filepath.Join(job, "user.txt"), []byte("keep"), 0600); e != nil {
					t.Fatal(e)
				}
			}
			if mode == "outside" {
				parent = t.TempDir()
			}
			tries := 0
			err := retireJob(parent, job, st, func(n string) error {
				tries++
				if mode == "other" {
					return errors.New("disk error")
				}
				if mode == "released" && tries == 2 {
					return os.Remove(n)
				}
				return windows.ERROR_SHARING_VIOLATION
			})
			if tries != map[string]int{"released": 2, "locked": 5, "other": 1}[mode] || (err == nil) != (mode == "released") {
				t.Fatal(tries, err)
			}
			if mode == "foreign" {
				if b, e := os.ReadFile(filepath.Join(job, "user.txt")); e != nil || string(b) != "keep" {
					t.Fatal("foreign file lost")
				}
			}
		})
	}
}
