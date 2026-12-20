package picore

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

// Only retire a directory created by this invocation. Retry transient
// Windows denials briefly, without sweeping the parent or following links.
func retireJob(parent, job string, id os.FileInfo, remove func(string) error) error {
	if id == nil || !id.IsDir() || filepath.Dir(job) != filepath.Clean(parent) || !strings.HasPrefix(filepath.Base(job), "native-") {
		return errScope
	}
	for attempt := 0; ; attempt++ {
		now, e := os.Lstat(job)
		if os.IsNotExist(e) {
			return nil
		}
		if e != nil || !os.SameFile(id, now) || now.Mode()&os.ModeSymlink != 0 {
			return errScope
		}
		entries, e := os.ReadDir(job)
		if e != nil {
			return e
		}
		for _, d := range entries {
			if !d.IsDir() || d.Type()&os.ModeSymlink != 0 {
				return errScope
			}
			switch d.Name() {
			case "source", "tmp", "modules", "gopath":
			default:
				return errScope
			}
		}
		e = remove(job)
		if e == nil || attempt >= 4 || !(errors.Is(e, windows.ERROR_SHARING_VIOLATION) || errors.Is(e, windows.ERROR_ACCESS_DENIED) || errors.Is(e, windows.ERROR_DIR_NOT_EMPTY)) {
			return e
		}
		time.Sleep((20 << attempt) * time.Millisecond)
	}
}
func waitForEmptyJob(job windows.Handle) error {
	// JOBOBJECT_BASIC_ACCOUNTING_INFORMATION in WinNT.h
	var stats struct {
		User, Kernel, PeriodUser, PeriodKernel int64
		PageFaults, Total, Active, Terminated  uint32
	}
	until := time.Now().Add(2 * time.Second)
	for {
		if e := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&stats)), uint32(unsafe.Sizeof(stats)), nil); e != nil {
			return e
		}
		if stats.Active == 0 {
			return nil
		}
		if time.Now().After(until) {
			return errors.New("Go child processes did not exit in time")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
