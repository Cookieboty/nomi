//go:build darwin

package fileclip

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation -framework AppKit
#import <Foundation/Foundation.h>
#import <AppKit/AppKit.h>
#include <stdlib.h>

// nomiClipboardSetFilesMain：必须在主线程调用，清空剪贴板后写入一组文件 URL。
// 用 writeObjects:（NSURL 走 public.file-url），访达 / 邮件 / 桌面都能接收。
// cut=1 时再写一个私有类型做剪切标记（访达忽略，本应用自己认）。
// 失败返回 strdup 的错误描述，成功返回 NULL。
static char *nomiClipboardSetFilesMain(const char **paths, int n, int cut, const char *markerType) {
	@autoreleasepool {
		NSPasteboard *pb = [NSPasteboard generalPasteboard];
		[pb clearContents];
		NSMutableArray *urls = [NSMutableArray arrayWithCapacity:(NSUInteger)n];
		for (int i = 0; i < n; i++) {
			if (paths[i] == NULL) continue;
			NSString *p = [NSString stringWithUTF8String:paths[i]];
			if (p == nil || p.length == 0) continue;
			[urls addObject:[NSURL fileURLWithPath:p]];
		}
		if (urls.count == 0) {
			return strdup("no valid paths");
		}
		if (![pb writeObjects:urls]) {
			return strdup("writeObjects failed");
		}
		if (cut) {
			NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
			NSString *marker = [NSString stringWithUTF8String:markerType];
			[item setString:@"1" forType:marker];
			[pb writeObjects:@[item]];
			[item release];
		}
		return NULL;
	}
}

static char *nomiClipboardSetFiles(const char **paths, int n, int cut, const char *markerType) {
	if ([NSThread isMainThread]) {
		return nomiClipboardSetFilesMain(paths, n, cut, markerType);
	}
	__block char *res = NULL;
	dispatch_sync(dispatch_get_main_queue(), ^{
		res = nomiClipboardSetFilesMain(paths, n, cut, markerType);
	});
	return res;
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

func supported() bool { return true }

func set(paths []string, cut bool) error {
	n := len(paths)
	// C 侧按 char* 数组取，Go 侧保持同样大小的数组，调用结束后统一释放。
	arr := make([]*C.char, n)
	for i, p := range paths {
		arr[i] = C.CString(p)
	}
	defer func() {
		for _, p := range arr {
			if p != nil {
				C.free(unsafe.Pointer(p))
			}
		}
	}()
	marker := C.CString(MarkerType)
	defer C.free(unsafe.Pointer(marker))

	cutFlag := C.int(0)
	if cut {
		cutFlag = 1
	}
	if e := C.nomiClipboardSetFiles((**C.char)(unsafe.Pointer(&arr[0])), C.int(n), cutFlag, marker); e != nil {
		defer C.free(unsafe.Pointer(e))
		return errors.New(C.GoString(e))
	}
	return nil
}
