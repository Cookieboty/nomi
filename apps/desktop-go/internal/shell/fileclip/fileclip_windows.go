//go:build windows

package fileclip

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	cfHDrop        = 15
	gmemMoveable   = 0x0002
	dropEffectCopy = 1
	dropEffectMove = 2
)

var (
	user32DLL            = windows.NewLazySystemDLL("user32.dll")
	kernel32DLL          = windows.NewLazySystemDLL("kernel32.dll")
	procOpenClipboard    = user32DLL.NewProc("OpenClipboard")
	procCloseClipboard   = user32DLL.NewProc("CloseClipboard")
	procEmptyClipboard   = user32DLL.NewProc("EmptyClipboard")
	procSetClipboardData = user32DLL.NewProc("SetClipboardData")
	procRegClipFormatW   = user32DLL.NewProc("RegisterClipboardFormatW")
	procGlobalAlloc      = kernel32DLL.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32DLL.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32DLL.NewProc("GlobalUnlock")
	procGlobalFree       = kernel32DLL.NewProc("GlobalFree")
	procRtlMoveMemory    = kernel32DLL.NewProc("RtlMoveMemory")
)

func supported() bool { return true }

func allocHGlobal(data []byte) (uintptr, error) {
	if len(data) == 0 {
		return 0, errors.New("fileclip: empty buffer")
	}
	hMem, _, err := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if hMem == 0 {
		return 0, fmt.Errorf("fileclip: GlobalAlloc: %w", err)
	}
	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return 0, fmt.Errorf("fileclip: GlobalLock: %w", err)
	}
	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	procGlobalUnlock.Call(hMem)
	return hMem, nil
}

func openClipboardWithRetry() error {
	var lastErr error
	for i := 0; i < 3; i++ {
		r, _, err := procOpenClipboard.Call(0)
		if r != 0 {
			return nil
		}
		lastErr = err
		time.Sleep(10 * time.Millisecond)
	}
	return fmt.Errorf("fileclip: OpenClipboard: %w", lastErr)
}

func set(paths []string, cut bool) error {
	dropBuf := BuildDropFiles(paths)
	// 只有 20 字节头 + 2 字节尾 NUL 说明没有有效路径
	if len(dropBuf) <= 22 {
		return errors.New("fileclip: no valid paths")
	}
	if err := openClipboardWithRetry(); err != nil {
		return err
	}
	defer procCloseClipboard.Call()

	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("fileclip: EmptyClipboard: %w", err)
	}

	hDrop, err := allocHGlobal(dropBuf)
	if err != nil {
		return err
	}
	if r, _, err := procSetClipboardData.Call(cfHDrop, hDrop); r == 0 {
		procGlobalFree.Call(hDrop)
		return fmt.Errorf("fileclip: SetClipboardData(CF_HDROP): %w", err)
	}

	// 写入 Preferred DropEffect，供资源管理器区分复制（DROPEFFECT_COPY）与剪切（DROPEFFECT_MOVE）
	if namePtr, err := windows.UTF16PtrFromString("Preferred DropEffect"); err == nil {
		if cfEffect, _, _ := procRegClipFormatW.Call(uintptr(unsafe.Pointer(namePtr))); cfEffect != 0 {
			var effectBuf [4]byte
			effect := uint32(dropEffectCopy)
			if cut {
				effect = dropEffectMove
			}
			binary.LittleEndian.PutUint32(effectBuf[:], effect)
			if hEffect, err := allocHGlobal(effectBuf[:]); err == nil {
				if r, _, _ := procSetClipboardData.Call(cfEffect, hEffect); r == 0 {
					procGlobalFree.Call(hEffect)
				}
			}
		}
	}
	return nil
}
