//go:build windows

package hostadapter

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

func diskSpaceForPath(p string) (total, free uint64) {
	if p == "" {
		return 0, 0
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return 0, 0
	}
	ptr, err := windows.UTF16PtrFromString(abs)
	if err != nil {
		return 0, 0
	}
	var freeAvail, totalBytes, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(ptr, &freeAvail, &totalBytes, &totalFree); err != nil {
		return 0, 0
	}
	return totalBytes, freeAvail
}
