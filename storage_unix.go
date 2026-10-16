//go:build !windows

package justworks

import (
	"os"
	"syscall"
)

func checkFileOwner(info os.FileInfo) error {
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || stat.Uid != uint32(os.Getuid()) {
		return &StorageError{"OAuth cache must be owned by the current user"}
	}
	return nil
}
func syncDirectory(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
