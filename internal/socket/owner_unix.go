//go:build !windows

package socket

import (
	"os"
	"syscall"
)

// ownedByOther reports whether another user created the file at path.
func ownedByOther(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) != os.Getuid()
}
