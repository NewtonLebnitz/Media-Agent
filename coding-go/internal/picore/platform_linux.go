package picore

import (
	"os"
	"syscall"
)

const (
	connReset   = syscall.ECONNRESET
	connRefused = syscall.ECONNREFUSED
	connTimeout = syscall.ETIMEDOUT
)

func singleFile(f *os.File) bool {
	i, e := f.Stat()
	return e == nil && i.Sys().(*syscall.Stat_t).Nlink == 1
}
func lock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }

func publishState(tmp, name string) error { return os.Rename(tmp, name) }
