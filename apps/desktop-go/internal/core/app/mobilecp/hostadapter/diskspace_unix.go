//go:build !windows

package hostadapter

import "syscall"

func diskSpaceForPath(p string) (total, free uint64) {
	if p == "" {
		return 0, 0
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(p, &st); err != nil {
		return 0, 0
	}
	bsize := uint64(st.Bsize)
	return st.Blocks * bsize, st.Bavail * bsize
}
