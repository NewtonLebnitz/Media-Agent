package picore

import (
	"os"
	"syscall"
)

func singleFile(f *os.File) bool {
	i, e := f.Stat()
	return e == nil && i.Sys().(*syscall.Stat_t).Nlink == 1
}
func lock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }
