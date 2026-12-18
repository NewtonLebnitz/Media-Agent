package picore

import (
	"golang.org/x/sys/windows"
	"os"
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
