//go:build !windows

package basesync

import (
	"os"
	"syscall"
)

// lockFile usa flock, igual que writer_lock de Base fuera de Windows.
func lockFile(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}

func unlockFile(file *os.File) error { return syscall.Flock(int(file.Fd()), syscall.LOCK_UN) }
