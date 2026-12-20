package picore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PROC_THREAD_ATTRIBUTE_JOB_LIST, available on Windows 10+. Assignment at
// creation avoids an interval in which an untracked child could escape.
// Job limits control resources, not access to files, credentials or sockets.
const jobList = 0x0002000d
const nativeJobBytes = 512 << 20

func launchGo(job windows.Handle, args, env []string, dir string, output *os.File) (windows.Handle, error) {
	app, err := windows.UTF16PtrFromString(args[0])
	if err != nil {
		return 0, err
	}
	cmd, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		return 0, err
	}
	cwd, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	if len(env) == 0 || strings.ContainsRune(strings.Join(env, ""), 0) {
		return 0, errScope
	}
	sort.Strings(env)
	block := utf16.Encode([]rune(strings.Join(env, "\x00") + "\x00\x00"))
	nul, err := os.Open(os.DevNull)
	if err != nil {
		return 0, err
	}
	defer nul.Close()
	handles := [2]windows.Handle{windows.Handle(nul.Fd()), windows.Handle(output.Fd())}
	for _, h := range handles {
		if err = windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			return 0, err
		}
	}
	list, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return 0, err
	}
	defer list.Delete()
	if err = list.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), unsafe.Sizeof(handles)); err != nil {
		return 0, err
	}
	if err = list.Update(jobList, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return 0, err
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: list.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = handles[0], handles[1], handles[1]
	var pi windows.ProcessInformation
	err = windows.CreateProcess(app, cmd, nil, nil, true, windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_NO_WINDOW|windows.CREATE_UNICODE_ENVIRONMENT, &block[0], cwd, &si.StartupInfo, &pi)
	if err != nil {
		return 0, fmt.Errorf("cannot start a job-limited process: %w", err)
	}
	windows.CloseHandle(pi.Thread)
	return pi.Process, nil
}

type nativeResult struct {
	output []byte
	exit   int
	peak   uintptr
}

func runJob(ctx context.Context, args, env []string, dir string, limit uintptr) (nativeResult, error) {
	var result nativeResult
	result.exit = -1
	if err := ctx.Err(); err != nil {
		return result, err
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return result, err
	}
	defer windows.CloseHandle(job)
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_JOB_MEMORY | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
	limits.BasicLimitInformation.ActiveProcessLimit = 12
	limits.JobMemoryLimit = limit
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return result, err
	}
	rd, wr, err := os.Pipe()
	if err != nil {
		return result, err
	}
	defer rd.Close()
	process, err := launchGo(job, args, env, dir, wr)
	wr.Close()
	if err != nil {
		return result, err
	}
	defer windows.CloseHandle(process)
	const maxOutput = 256 << 10
	var data []byte
	var readErr error
	done := make(chan struct{})
	go func() {
		data, readErr = io.ReadAll(io.LimitReader(rd, maxOutput+1))
		close(done)
	}()
	for {
		state, e := windows.WaitForSingleObject(process, 75)
		if e != nil {
			err = e
			break
		}
		if err = ctx.Err(); err != nil {
			break
		}
		if state == windows.WAIT_OBJECT_0 {
			break
		}
		select {
		case <-done:
			if readErr != nil || len(data) > maxOutput {
				err = errors.New("Go command output exceeded limit or could not be read")
			}
		default:
		}
		if err != nil {
			break
		}
		if ram, commit := headroom(); unsafePressure(ram, commit) {
			err = fmt.Errorf("%w during execution (available/minimum: RAM %d/%d MiB, commit %d/%d MiB)", errPressure, ram, minRAM, commit, minCommit)
			break
		}
	}
	// A finished parent may have left descendants holding the pipe open.
	// Stop only this job, including on timeout, cancellation and read failure.
	if e := windows.TerminateJobObject(job, 1); e != nil {
		return result, e
	}
	if state, e := windows.WaitForSingleObject(process, 2000); e != nil || state != windows.WAIT_OBJECT_0 {
		return result, errors.New("Go process cleanup could not be confirmed")
	}
	if e := waitForEmptyJob(job); e != nil {
		return result, e
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		return result, errors.New("Go output did not close")
	}
	if err != nil {
		return result, err
	}
	if readErr != nil || len(data) > maxOutput {
		return result, errors.New("Go command output incomplete or over limit")
	}
	var status uint32
	if err = windows.GetExitCodeProcess(process, &status); err != nil {
		return result, err
	}
	if err = windows.QueryInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)), nil); err != nil {
		return result, err
	}
	result.output, result.exit, result.peak = data, int(status), limits.PeakJobMemoryUsed
	return result, nil
}
