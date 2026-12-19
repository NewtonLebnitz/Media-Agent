package picore

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

const (
	connReset   = windows.WSAECONNRESET
	connRefused = windows.WSAECONNREFUSED
	connTimeout = windows.WSAETIMEDOUT
)

func singleFile(f *os.File) bool {
	var i windows.ByHandleFileInformation
	return windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &i) == nil && i.NumberOfLinks == 1 && i.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0
}
func lock(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
}

// A reader without FILE_SHARE_DELETE can briefly prevent replacement.
// Retry only the same flushed local file. Never remove the destination or
// repeat the operation (possibly a paid request) that produced the state.
func publishState(tmp, name string) error {
	err := os.Rename(tmp, name)
	for _, ms := range []time.Duration{5, 15, 35, 70, 125} {
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_LOCK_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			break
		}
		time.Sleep(ms * time.Millisecond)
		err = os.Rename(tmp, name)
	}
	return err
}
