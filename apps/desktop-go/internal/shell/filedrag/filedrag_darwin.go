//go:build darwin

package filedrag

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <stdlib.h>

@class NomiDragSource;

// 拖拽源：整个拖拽过程要一直活着（AppKit 不 retain source），用静态引用保住。
static NomiDragSource *gSource = nil;

@interface NomiDragSource : NSObject <NSDraggingSource>
@end

@implementation NomiDragSource
// 一律复制：拖到访达 = 复制一份，不会把工作区里的文件搬走。
- (NSDragOperation)draggingSession:(NSDraggingSession *)session
    sourceOperationMaskForDraggingContext:(NSDraggingContext)context {
	return NSDragOperationCopy;
}
- (void)draggingSession:(NSDraggingSession *)session
            endedAtPoint:(NSPoint)screenPoint
               operation:(NSDragOperation)operation {
	if (gSource != nil) {
		[gSource release];
		gSource = nil;
	}
}
@end

// nomiBeginFileDrag：建拖拽项并起拖。必须在主线程调用。
static void nomiBeginFileDrag(void *nsWindowPtr, const char **paths, int n) {
	@autoreleasepool {
		NSWindow *win = (NSWindow *)nsWindowPtr;
		if (win == nil) win = [NSApp keyWindow];
		NSView *view = [win contentView];
		if (view == nil) return;

		NSMutableArray<NSDraggingItem *> *items = [NSMutableArray arrayWithCapacity:(NSUInteger)n];
		int made = 0;
		for (int i = 0; i < n; i++) {
			if (paths[i] == NULL) continue;
			NSString *p = [NSString stringWithUTF8String:paths[i]];
			if (p.length == 0) continue;
			// 只用 file URL：系统按这个类型去磁盘上取**真实文件内容**（这正是网页拖拽做不到的）。
			NSURL *url = [NSURL fileURLWithPath:p];
			NSPasteboardItem *pb = [[NSPasteboardItem alloc] init];
			[pb setString:url.absoluteString forType:NSPasteboardTypeFileURL];
			NSDraggingItem *item = [[NSDraggingItem alloc] initWithPasteboardWriter:pb];
			NSImage *icon = [[NSWorkspace sharedWorkspace] iconForFile:p];
			if (icon == nil) icon = [NSImage imageNamed:NSImageNameMultipleDocuments];
			icon.size = NSMakeSize(32, 32);

			NSPoint mouseWin = [win mouseLocationOutsideOfEventStream];
			NSPoint inView = [view convertPoint:mouseWin fromView:nil];
			// 拖拽图像与鼠标热点：多选时逐个错开，看得出拖了几份
			CGFloat offset = (CGFloat)(made % 4) * 6.0f;
			[item setDraggingFrame:NSMakeRect(inView.x - 16 - offset, inView.y - 16 + offset, 32, 32)
			              contents:icon];
			[items addObject:item];
			[item release];
			[pb release];
			made++;
		}
		if (items.count == 0) return;

		// 起始事件：优先拿 AppKit 当前正在处理的事件（真实鼠标事件最可靠，
		// 这条路径与 Tauri 的 start_drag 一致）；拿不到才合成一个左键按下。
		NSEvent *event = [NSApp currentEvent];
		BOOL usable = event != nil &&
			(event.type == NSEventTypeLeftMouseDown ||
			 event.type == NSEventTypeLeftMouseDragged ||
			 event.type == NSEventTypeLeftMouseUp);
		if (!usable) {
			NSPoint screenPt = [NSEvent mouseLocation];
			NSPoint winPt = [win convertPointFromScreen:screenPt];
			event = [NSEvent mouseEventWithType:NSEventTypeLeftMouseDown
			                              location:winPt
			                         modifierFlags:0
			                             timestamp:[[NSProcessInfo processInfo] systemUptime]
			                          windowNumber:[win windowNumber]
			                               context:nil
			                           eventNumber:0
			                            clickCount:1
			                              pressure:1.0];
		}
		// 鼠标已经松开（用户手抬得太快）：起拖会变成一个跟不住鼠标的幽灵拖拽，不如不起。
		if (([NSEvent pressedMouseButtons] & 1) == 0) return;
		if (gSource != nil) { [gSource release]; gSource = nil; }
		gSource = [[NomiDragSource alloc] init];
		// 这个调用会跑完整个拖拽的嵌套事件循环，结束后才返回。
		[view beginDraggingSessionWithItems:items event:event source:gSource];
	}
}

// nomiDragFiles：把建字符串、起拖都放到主线程，并在 block 里读完之后释放 paths。
// paths 由 Go 用 C.malloc 分配，所有权交给这里。
static void nomiDragFiles(void *nsWindowPtr, char **paths, int n) {
	dispatch_async(dispatch_get_main_queue(), ^{
		nomiBeginFileDrag(nsWindowPtr, (const char **)paths, n);
		for (int i = 0; i < n; i++) {
			if (paths[i] != NULL) free(paths[i]);
		}
		free(paths);
	});
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

func supported() bool { return true }

func begin(win unsafe.Pointer, paths []string) error {
	n := len(paths)
	// 用 C.malloc 分配数组：dispatch_async 会在 Go 函数返回后才读它，
	// Go 里分配的切片那时可能已经被回收（use-after-free）。所有权交给 C 侧释放。
	size := C.size_t(n) * C.size_t(unsafe.Sizeof((*C.char)(nil)))
	mem := C.malloc(size)
	if mem == nil {
		return errors.New("filedrag: out of memory")
	}
	slots := unsafe.Slice((**C.char)(mem), n)
	for i, p := range paths {
		slots[i] = C.CString(p)
	}
	C.nomiDragFiles(win, (**C.char)(mem), C.int(n))
	return nil
}
