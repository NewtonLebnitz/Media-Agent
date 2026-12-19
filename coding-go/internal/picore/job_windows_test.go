package picore

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestNativeWorkerFixture(t *testing.T) {
	switch os.Getenv("MEDIA_TEST_CASE") {
	case "ok":
		if os.Getenv("MEDIA_PARENT_MARKER") != "" {
			os.Exit(41)
		}
		fmt.Println("worker-ok")
	case "overflow":
		fmt.Print(strings.Repeat("a", 300<<10))
	case "wait":
		time.Sleep(8 * time.Second)
	case "child":
		c := exec.Command(os.Args[0], "-test.run=^TestNativeWorkerFixture$")
		c.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot"), "MEDIA_TEST_CASE=wait"}
		c.Stdout = os.Stdout
		if c.Start() != nil {
			os.Exit(42)
		}
		fmt.Println(c.Process.Pid)
	case "memory":
		// Prove the active limit without exhausting host memory.
		small, e := windows.VirtualAlloc(0, 1<<20, windows.MEM_RESERVE|windows.MEM_COMMIT, windows.PAGE_READWRITE)
		if e != nil {
			os.Exit(44)
		}
		windows.VirtualFree(small, 0, windows.MEM_RELEASE)
		p, err := windows.VirtualAlloc(0, 96<<20, windows.MEM_RESERVE|windows.MEM_COMMIT, windows.PAGE_READWRITE)
		if err == nil {
			windows.VirtualFree(p, 0, windows.MEM_RELEASE)
			os.Exit(43)
		}
		if !errors.Is(err, windows.ERROR_COMMITMENT_LIMIT) && !errors.Is(err, windows.ERROR_NOT_ENOUGH_MEMORY) {
			fmt.Println(err)
			os.Exit(45)
		}
		fmt.Println("limited")
	default:
		return
	}
	os.Exit(0)
}

func TestNativeJob(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEDIA_PARENT_MARKER", "do-not-pass")
	for _, tc := range []string{"ok", "wait", "overflow", "memory", "child"} {
		t.Run(tc, func(t *testing.T) {
			limit := nativeJobBytes
			d := 5 * time.Second
			if tc == "wait" {
				d = 300 * time.Millisecond
			}
			if tc == "memory" {
				limit = 112 << 20
			}
			ctx, cancel := context.WithTimeout(context.Background(), d)
			defer cancel()
			system, err := windows.GetSystemDirectory()
			if err != nil {
				t.Fatal(err)
			}
			r, err := runJob(ctx, []string{exe, "-test.run=^TestNativeWorkerFixture$"}, []string{"MEDIA_TEST_CASE=" + tc, "SystemRoot=" + filepath.Dir(system)}, t.TempDir(), uintptr(limit))
			if tc == "wait" {
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatal(err)
				}
				return
			}
			if tc == "overflow" {
				if err == nil || !strings.Contains(err.Error(), "limit") {
					t.Fatal(err)
				}
				return
			}
			if err != nil || r.exit != 0 || r.peak == 0 || tc != "memory" && r.peak > uintptr(limit) {
				t.Fatal(err, r.exit, r.peak, string(r.output))
			}
			out := strings.TrimSpace(string(r.output))
			if tc == "ok" && out != "worker-ok" || tc == "memory" && out != "limited" {
				t.Fatal(out)
			}
			if tc == "child" {
				pid, err := strconv.Atoi(out)
				if err != nil {
					t.Fatal(err)
				}
				h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
				if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				defer windows.CloseHandle(h)
				if state, err := windows.WaitForSingleObject(h, 1000); err != nil || state != windows.WAIT_OBJECT_0 {
					t.Fatal("surviving child", err)
				}
			}
		})
	}
}
func TestNativeLibraryBuild(t *testing.T) {
	// Use the already installed toolchain. Keep output and state under TempDir.
	goexe, err := exec.LookPath("go.exe")
	if err != nil {
		t.Skip("no Go compiler on PATH")
	}
	t.Setenv("MEDIA_CODE_NATIVE_GO", goexe)
	t.Setenv("MEDIA_CODE_GO_DOWNLOADS", "")
	r, err := newRunner(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	src := files{"go.mod": "module example.org/lib\n\ngo 1.21\n", "a.go": "package lib\nconst A=1\n", "b/b.go": "package b\nconst B=1\n"}
	for _, valid := range []bool{true, false} {
		if !valid {
			src["b/b.go"] = "package b\nconst B=missing\n"
		}
		result, e := r.run(context.Background(), src, "go build ./...")
		if e != nil || result.Pass != valid {
			t.Fatal(e, result.Output)
		}
	}
}
