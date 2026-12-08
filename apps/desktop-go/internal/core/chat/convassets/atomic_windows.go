//go:build windows

package convassets

import "golang.org/x/sys/windows"

func publish(src, dst string) error {
	from, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	// Materialize marks delivery snapshots read-only (0400 -> FILE_ATTRIBUTE_READONLY),
	// which makes MoveFileEx(MOVEFILE_REPLACE_EXISTING) fail with ERROR_ACCESS_DENIED on
	// subsequent reads. Clear READONLY only on existing plain files, never reparse points.
	if attrs, attrErr := windows.GetFileAttributes(to); attrErr == nil &&
		attrs&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) == 0 &&
		attrs&windows.FILE_ATTRIBUTE_READONLY != 0 {
		_ = windows.SetFileAttributes(to, attrs&^windows.FILE_ATTRIBUTE_READONLY)
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
