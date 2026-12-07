//go:build windows

package filedrag

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
	"unsafe"
)

func TestWindowsCOMLayout(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 8 {
		if got := unsafe.Sizeof(formatEtc{}); got != 32 {
			t.Fatalf("sizeof(formatEtc)=%d want 32", got)
		}
		if got := unsafe.Offsetof(formatEtc{}.ptd); got != 8 {
			t.Fatalf("offsetof(formatEtc.ptd)=%d want 8", got)
		}
		if got := unsafe.Sizeof(stgMedium{}); got != 24 {
			t.Fatalf("sizeof(stgMedium)=%d want 24", got)
		}
		if got := unsafe.Offsetof(stgMedium{}.data); got != 8 {
			t.Fatalf("offsetof(stgMedium.data)=%d want 8", got)
		}
	} else {
		if got := unsafe.Sizeof(formatEtc{}); got != 20 {
			t.Fatalf("sizeof(formatEtc)=%d want 20", got)
		}
		if got := unsafe.Sizeof(stgMedium{}); got != 12 {
			t.Fatalf("sizeof(stgMedium)=%d want 12", got)
		}
	}
}

func TestWindowsDropSourceAndDataObject(t *testing.T) {
	srcPtr, err := allocComObject(uintptr(unsafe.Pointer(&dropSrcVtbl[0])), iidIDropSource, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer comRelease(srcPtr)

	if hr := dropSourceQueryContinueDrag(srcPtr, 1, mkLButton); hr != dragDropSCancel {
		t.Fatalf("esc hr=0x%x want DRAGDROP_S_CANCEL", hr)
	}
	if hr := dropSourceQueryContinueDrag(srcPtr, 0, 0); hr != dragDropSDrop {
		t.Fatalf("release hr=0x%x want DRAGDROP_S_DROP", hr)
	}
	if hr := dropSourceQueryContinueDrag(srcPtr, 0, mkLButton); hr != sOK {
		t.Fatalf("hold hr=0x%x want S_OK", hr)
	}

	dataPtr, err := allocComObject(uintptr(unsafe.Pointer(&dataObjVtbl[0])), iidIDataObject, []string{`C:\tmp\a.txt`})
	if err != nil {
		t.Fatal(err)
	}
	defer comRelease(dataPtr)

	var outPtr uintptr
	if hr := comQueryInterface(dataPtr, uintptr(unsafe.Pointer(&iidIDataObject)), uintptr(unsafe.Pointer(&outPtr))); hr != sOK || outPtr != dataPtr {
		t.Fatalf("QueryInterface hr=0x%x out=0x%x", hr, outPtr)
	}
	comRelease(outPtr)

	fe := formatEtc{cfFormat: cfHDrop, dwAspect: dvAspectContent, lindex: -1, tymed: tymedHGlobal}
	if hr := dataObjectQueryGetData(dataPtr, uintptr(unsafe.Pointer(&fe))); hr != sOK {
		t.Fatalf("QueryGetData hr=0x%x", hr)
	}
	var med stgMedium
	if hr := dataObjectGetData(dataPtr, uintptr(unsafe.Pointer(&fe)), uintptr(unsafe.Pointer(&med))); hr != sOK {
		t.Fatalf("GetData hr=0x%x", hr)
	}
	defer procGlobalFree.Call(med.data)
	if med.tymed != tymedHGlobal || med.data == 0 {
		t.Fatalf("unexpected medium: %+v", med)
	}

	locked, _, _ := procGlobalLock.Call(med.data)
	if locked == 0 {
		t.Fatal("GlobalLock failed")
	}
	defer procGlobalUnlock.Call(med.data)
	var header [20]byte
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&header[0])), locked, 20)
	if binary.LittleEndian.Uint32(header[0:4]) != 20 || binary.LittleEndian.Uint32(header[16:20]) != 1 {
		t.Fatalf("bad DROPFILES header: %v", header)
	}
	wantUnits := utf16.Encode([]rune(`C:\tmp\a.txt`))
	raw := make([]byte, len(wantUnits)*2)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&raw[0])), locked+20, uintptr(len(raw)))
	for i, u := range wantUnits {
		if got := binary.LittleEndian.Uint16(raw[i*2 : i*2+2]); got != u {
			t.Fatalf("unit[%d]=%d want %d", i, got, u)
		}
	}
}
