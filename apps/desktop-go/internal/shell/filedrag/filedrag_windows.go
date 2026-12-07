//go:build windows

package filedrag

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell/fileclip"
)

const (
	sOK                   = uintptr(0x00000000)
	sFalse                = uintptr(0x00000001)
	eInvalidArg           = uintptr(0x80070057)
	eNoInterface          = uintptr(0x80004002)
	eNotImpl              = uintptr(0x80004001)
	rpcEChangedMode       = uintptr(0x80010106)
	dvEFormatEtc          = uintptr(0x80040064)
	oleEAdviseNotSupp     = uintptr(0x80040003)
	dataSSameFormatEtc    = uintptr(0x00040130)
	dragDropSDrop         = uintptr(0x00040100)
	dragDropSCancel       = uintptr(0x00040101)
	dragDropSDefaultCurs  = uintptr(0x00040102)
	dropEffectCopy        = uintptr(1)
	cfHDrop               = uint16(15)
	dvAspectContent       = uint32(1)
	tymedHGlobal          = uint32(1)
	datadirGet            = uint32(1)
	gmemMoveable          = uintptr(0x0002)
	lmemZeroInit          = uintptr(0x0040)
	vkLButton             = uintptr(0x01)
	mkLButton             = uintptr(0x0001)
)

var (
	iidIUnknown    = windows.GUID{Data1: 0x00000000, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIDataObject = windows.GUID{Data1: 0x0000010E, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIDropSource = windows.GUID{Data1: 0x00000121, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}

	ole32DLL                 = windows.NewLazySystemDLL("ole32.dll")
	shell32DLL               = windows.NewLazySystemDLL("shell32.dll")
	user32DLL                = windows.NewLazySystemDLL("user32.dll")
	kernel32DLL              = windows.NewLazySystemDLL("kernel32.dll")
	procOleInitialize        = ole32DLL.NewProc("OleInitialize")
	procOleUninitialize      = ole32DLL.NewProc("OleUninitialize")
	procDoDragDrop           = ole32DLL.NewProc("DoDragDrop")
	procSHCreateStdEnumFmt   = shell32DLL.NewProc("SHCreateStdEnumFmtEtc")
	procGetAsyncKeyState     = user32DLL.NewProc("GetAsyncKeyState")
	procLocalAlloc           = kernel32DLL.NewProc("LocalAlloc")
	procLocalFree            = kernel32DLL.NewProc("LocalFree")
	procGlobalAlloc          = kernel32DLL.NewProc("GlobalAlloc")
	procGlobalLock           = kernel32DLL.NewProc("GlobalLock")
	procGlobalUnlock         = kernel32DLL.NewProc("GlobalUnlock")
	procGlobalFree           = kernel32DLL.NewProc("GlobalFree")
	procRtlMoveMemory        = kernel32DLL.NewProc("RtlMoveMemory")
)

type formatEtc struct {
	cfFormat uint16
	_        [2]byte
	ptd      uintptr
	dwAspect uint32
	lindex   int32
	tymed    uint32
}

type stgMedium struct {
	tymed          uint32
	data           uintptr
	pUnkForRelease uintptr
}

type comHeader struct {
	vtable uintptr
	id     uintptr
}

type comState struct {
	refCount int32
	iid      windows.GUID
	paths    []string
}

var (
	comNextID   atomic.Uintptr
	comStates   sync.Map // uintptr -> *comState
	vtableOnce  sync.Once
	dropSrcVtbl [5]uintptr
	dataObjVtbl [12]uintptr
)

func supported() bool { return true }

func initVtables() {
	vtableOnce.Do(func() {
		dropSrcVtbl = [5]uintptr{
			syscall.NewCallback(comQueryInterface),
			syscall.NewCallback(comAddRef),
			syscall.NewCallback(comRelease),
			syscall.NewCallback(dropSourceQueryContinueDrag),
			syscall.NewCallback(dropSourceGiveFeedback),
		}
		dataObjVtbl = [12]uintptr{
			syscall.NewCallback(comQueryInterface),
			syscall.NewCallback(comAddRef),
			syscall.NewCallback(comRelease),
			syscall.NewCallback(dataObjectGetData),
			syscall.NewCallback(dataObjectGetDataHere),
			syscall.NewCallback(dataObjectQueryGetData),
			syscall.NewCallback(dataObjectGetCanonicalFormatEtc),
			syscall.NewCallback(dataObjectSetData),
			syscall.NewCallback(dataObjectEnumFormatEtc),
			syscall.NewCallback(dataObjectDAdvise),
			syscall.NewCallback(dataObjectDUnadvise),
			syscall.NewCallback(dataObjectEnumDAdvise),
		}
	})
}

func readComHeader(this uintptr) (comHeader, bool) {
	if this == 0 {
		return comHeader{}, false
	}
	var hdr comHeader
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&hdr)), this, unsafe.Sizeof(hdr))
	return hdr, true
}

func stateOf(this uintptr) (*comState, bool) {
	hdr, ok := readComHeader(this)
	if !ok || hdr.id == 0 {
		return nil, false
	}
	v, ok := comStates.Load(hdr.id)
	if !ok {
		return nil, false
	}
	return v.(*comState), true
}

func allocComObject(vtable uintptr, iid windows.GUID, paths []string) (uintptr, error) {
	initVtables()
	id := comNextID.Add(1)
	st := &comState{refCount: 1, iid: iid, paths: paths}
	comStates.Store(id, st)

	mem, _, err := procLocalAlloc.Call(lmemZeroInit, unsafe.Sizeof(comHeader{}))
	if mem == 0 {
		comStates.Delete(id)
		return 0, fmt.Errorf("filedrag: LocalAlloc: %w", err)
	}
	hdr := comHeader{vtable: vtable, id: id}
	procRtlMoveMemory.Call(mem, uintptr(unsafe.Pointer(&hdr)), unsafe.Sizeof(hdr))
	return mem, nil
}

func writePtr(dst uintptr, val uintptr) {
	if dst == 0 {
		return
	}
	procRtlMoveMemory.Call(dst, uintptr(unsafe.Pointer(&val)), unsafe.Sizeof(val))
}

func comQueryInterface(this, riid, ppvObject uintptr) uintptr {
	if ppvObject == 0 {
		return eInvalidArg
	}
	st, ok := stateOf(this)
	if !ok || riid == 0 {
		writePtr(ppvObject, 0)
		return eNoInterface
	}
	var want windows.GUID
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&want)), riid, unsafe.Sizeof(want))
	if want == iidIUnknown || want == st.iid {
		atomic.AddInt32(&st.refCount, 1)
		writePtr(ppvObject, this)
		return sOK
	}
	writePtr(ppvObject, 0)
	return eNoInterface
}

func comAddRef(this uintptr) uintptr {
	st, ok := stateOf(this)
	if !ok {
		return 0
	}
	return uintptr(atomic.AddInt32(&st.refCount, 1))
}

func comRelease(this uintptr) uintptr {
	hdr, ok := readComHeader(this)
	if !ok || hdr.id == 0 {
		return 0
	}
	v, ok := comStates.Load(hdr.id)
	if !ok {
		return 0
	}
	st := v.(*comState)
	n := atomic.AddInt32(&st.refCount, -1)
	if n <= 0 {
		comStates.Delete(hdr.id)
		procLocalFree.Call(this)
		return 0
	}
	return uintptr(n)
}

func dropSourceQueryContinueDrag(this, fEscapePressed, grfKeyState uintptr) uintptr {
	_ = this
	if uint32(fEscapePressed) != 0 {
		return dragDropSCancel
	}
	if grfKeyState&mkLButton == 0 {
		return dragDropSDrop
	}
	return sOK
}

func dropSourceGiveFeedback(this, dwEffect uintptr) uintptr {
	_, _ = this, dwEffect
	return dragDropSDefaultCurs
}

func acceptsFormatEtc(pFormatEtc uintptr) bool {
	if pFormatEtc == 0 {
		return false
	}
	var fe formatEtc
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&fe)), pFormatEtc, unsafe.Sizeof(fe))
	return fe.cfFormat == cfHDrop &&
		fe.dwAspect == dvAspectContent &&
		fe.lindex == -1 &&
		(fe.tymed&tymedHGlobal) != 0
}

func allocHGlobalBytes(data []byte) (uintptr, error) {
	if len(data) == 0 {
		return 0, errors.New("empty data")
	}
	hMem, _, err := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if hMem == 0 {
		return 0, err
	}
	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return 0, err
	}
	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	procGlobalUnlock.Call(hMem)
	return hMem, nil
}

func dataObjectGetData(this, pFormatEtc, pMedium uintptr) uintptr {
	if pFormatEtc == 0 || pMedium == 0 {
		return eInvalidArg
	}
	st, ok := stateOf(this)
	if !ok {
		return dvEFormatEtc
	}
	if !acceptsFormatEtc(pFormatEtc) {
		return dvEFormatEtc
	}
	dropBuf := fileclip.BuildDropFiles(st.paths)
	if len(dropBuf) <= 22 {
		return dvEFormatEtc
	}
	hMem, err := allocHGlobalBytes(dropBuf)
	if err != nil {
		return dvEFormatEtc
	}
	med := stgMedium{tymed: tymedHGlobal, data: hMem, pUnkForRelease: 0}
	procRtlMoveMemory.Call(pMedium, uintptr(unsafe.Pointer(&med)), unsafe.Sizeof(med))
	return sOK
}

func dataObjectGetDataHere(this, pFormatEtc, pMedium uintptr) uintptr {
	_, _, _ = this, pFormatEtc, pMedium
	return eNotImpl
}

func dataObjectQueryGetData(this, pFormatEtc uintptr) uintptr {
	_ = this
	if acceptsFormatEtc(pFormatEtc) {
		return sOK
	}
	return dvEFormatEtc
}

func dataObjectGetCanonicalFormatEtc(this, pFormatEtcIn, pFormatEtcOut uintptr) uintptr {
	_, _, _ = this, pFormatEtcIn, pFormatEtcOut
	return dataSSameFormatEtc
}

func dataObjectSetData(this, pFormatEtc, pMedium, fRelease uintptr) uintptr {
	_, _, _, _ = this, pFormatEtc, pMedium, fRelease
	return eNotImpl
}

func dataObjectEnumFormatEtc(this, dwDirection, ppEnum uintptr) uintptr {
	_ = this
	if ppEnum == 0 {
		return eInvalidArg
	}
	if uint32(dwDirection) != datadirGet {
		writePtr(ppEnum, 0)
		return eNotImpl
	}
	fe := formatEtc{
		cfFormat: cfHDrop,
		dwAspect: dvAspectContent,
		lindex:   -1,
		tymed:    tymedHGlobal,
	}
	hr, _, _ := procSHCreateStdEnumFmt.Call(1, uintptr(unsafe.Pointer(&fe)), ppEnum)
	return hr
}

func dataObjectDAdvise(this, pFormatEtc, advf, pAdvSink, pdwConn uintptr) uintptr {
	_, _, _, _, _ = this, pFormatEtc, advf, pAdvSink, pdwConn
	return oleEAdviseNotSupp
}

func dataObjectDUnadvise(this, dwConn uintptr) uintptr {
	_, _ = this, dwConn
	return oleEAdviseNotSupp
}

func dataObjectEnumDAdvise(this, ppEnum uintptr) uintptr {
	_, _ = this, ppEnum
	return oleEAdviseNotSupp
}

func begin(_ unsafe.Pointer, paths []string) error {
	// 鼠标左键已松开时不起拖，避免出现幽灵拖拽（与 macOS 一致）
	ks, _, _ := procGetAsyncKeyState.Call(vkLButton)
	if (uint16(ks) & 0x8000) == 0 {
		return nil
	}

	hr, _, _ := procOleInitialize.Call(0)
	needUninit := hr == sOK || hr == sFalse
	if !needUninit && hr != rpcEChangedMode {
		return fmt.Errorf("filedrag: OleInitialize failed: 0x%x", uint32(hr))
	}
	if needUninit {
		defer procOleUninitialize.Call()
	}

	dataPtr, err := allocComObject(uintptr(unsafe.Pointer(&dataObjVtbl[0])), iidIDataObject, paths)
	if err != nil {
		return err
	}
	defer comRelease(dataPtr)

	srcPtr, err := allocComObject(uintptr(unsafe.Pointer(&dropSrcVtbl[0])), iidIDropSource, nil)
	if err != nil {
		return err
	}
	defer comRelease(srcPtr)

	var dwEffect uint32
	res, _, _ := procDoDragDrop.Call(dataPtr, srcPtr, dropEffectCopy, uintptr(unsafe.Pointer(&dwEffect)))
	if int32(uint32(res)) < 0 {
		return fmt.Errorf("filedrag: DoDragDrop failed: 0x%x", uint32(res))
	}
	return nil
}
