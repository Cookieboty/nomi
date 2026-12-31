// 内置浏览器的 macOS 载体：WKWebView 作为对话窗口 contentView 的子视图。
//
// 本文件不开 ARC（与包内其它 Objective-C 写法一致），引用计数手写：
// create 里的 alloc 是「我们这一份」，subview 另有一份；close 时先移出父视图再 release。

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>
#include <string.h>

#include "_cgo_export.h"

// 导航事件回传给 Go（Go 侧按 handle 找到对应的 browser）
@interface NomiBrowserDelegate : NSObject <WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate>
@property(nonatomic, assign) int handle;
@end

static BOOL nomi_browser_url_allowed(NSURL *url) {
	if (url == nil) return NO;
	NSString *scheme = [[url scheme] lowercaseString];
	if (![scheme isEqualToString:@"http"] && ![scheme isEqualToString:@"https"]) return NO;
	if (url.host.length == 0) return NO;
	if (url.absoluteString.length > 8192) return NO;
	return YES;
}

int nomiBrowserURLAllowed(const char *raw) {
	if (raw == NULL) return 0;
	NSString *text = [[NSString stringWithUTF8String:raw]
		stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
	if (text == nil || text.length == 0) return 0;
	NSURL *url = [NSURL URLWithString:text];
	return nomi_browser_url_allowed(url) ? 1 : 0;
}

@implementation NomiBrowserDelegate

- (void)reportFinished:(BOOL)ok error:(NSError *)error {
	const char *message = NULL;
	if (!ok && error != nil) message = [[error localizedDescription] UTF8String];
	nomiBrowserDidLoad(self.handle, ok ? 1 : 0, (char *)message);
}

- (void)webView:(WKWebView *)view didFinishNavigation:(WKNavigation *)navigation {
	[self reportFinished:YES error:nil];
}

- (void)webView:(WKWebView *)view didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
	[self reportFinished:NO error:error];
}

- (void)webView:(WKWebView *)view didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
	[self reportFinished:NO error:error];
}

// 拦截 download 属性或无法直接预览 / attachment 响应，交给 WKDownload 原生落盘到用户下载目录。
- (void)webView:(WKWebView *)view
	decidePolicyForNavigationAction:(WKNavigationAction *)action
					decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler {
	if (@available(macOS 11.3, *)) {
		if (action.shouldPerformDownload) {
			decisionHandler(WKNavigationActionPolicyDownload);
			return;
		}
	}
	decisionHandler(WKNavigationActionPolicyAllow);
}

- (void)webView:(WKWebView *)view
	decidePolicyForNavigationResponse:(WKNavigationResponse *)navigationResponse
					  decisionHandler:(void (^)(WKNavigationResponsePolicy))decisionHandler {
	if (@available(macOS 11.3, *)) {
		BOOL isAttachment = NO;
		if ([navigationResponse.response isKindOfClass:[NSHTTPURLResponse class]]) {
			NSHTTPURLResponse *http = (NSHTTPURLResponse *)navigationResponse.response;
			NSString *disp = nil;
			for (NSString *key in http.allHeaderFields) {
				if ([[key lowercaseString] isEqualToString:@"content-disposition"]) {
					id val = http.allHeaderFields[key];
					if ([val isKindOfClass:[NSString class]]) disp = (NSString *)val;
					break;
				}
			}
			if (disp != nil) {
				NSString *trimmed = [[disp stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]] lowercaseString];
				if ([trimmed hasPrefix:@"attachment"]) isAttachment = YES;
			}
		}
		if (!navigationResponse.canShowMIMEType || isAttachment) {
			decisionHandler(WKNavigationResponsePolicyDownload);
			return;
		}
	}
	decisionHandler(WKNavigationResponsePolicyAllow);
}

- (void)webView:(WKWebView *)view
	navigationAction:(WKNavigationAction *)navigationAction
   didBecomeDownload:(WKDownload *)download API_AVAILABLE(macos(11.3)) {
	download.delegate = self;
}

- (void)webView:(WKWebView *)view
	navigationResponse:(WKNavigationResponse *)navigationResponse
	 didBecomeDownload:(WKDownload *)download API_AVAILABLE(macos(11.3)) {
	download.delegate = self;
}

static char nomiDownloadPathKey;

- (void)download:(WKDownload *)download
	decideDestinationUsingResponse:(NSURLResponse *)response
				 suggestedFilename:(NSString *)suggestedFilename
				 completionHandler:(void (^)(NSURL *destination))completionHandler API_AVAILABLE(macos(11.3)) {
	NSArray<NSString *> *paths = NSSearchPathForDirectoriesInDomains(NSDownloadsDirectory, NSUserDomainMask, YES);
	NSString *dir = paths.count > 0 ? paths[0] : [NSHomeDirectory() stringByAppendingPathComponent:@"Downloads"];
	NSString *clean = suggestedFilename != nil ? [suggestedFilename lastPathComponent] : @"";
	clean = [clean stringByReplacingOccurrencesOfString:@"\\" withString:@"_"];
	clean = [clean stringByReplacingOccurrencesOfString:@"/" withString:@"_"];
	clean = [clean stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
	if (clean.length == 0 || [clean isEqualToString:@"."] || [clean isEqualToString:@".."]) {
		clean = @"download";
	}
	NSFileManager *fm = [NSFileManager defaultManager];
	NSString *dest = [dir stringByAppendingPathComponent:clean];
	if ([fm fileExistsAtPath:dest]) {
		NSString *ext = [clean pathExtension];
		NSString *base = [clean stringByDeletingPathExtension];
		if (base.length == 0) base = @"download";
		for (NSUInteger i = 1; i < 10000; i++) {
			NSString *candidateName = ext.length > 0
				? [NSString stringWithFormat:@"%@ (%lu).%@", base, (unsigned long)i, ext]
				: [NSString stringWithFormat:@"%@ (%lu)", base, (unsigned long)i];
			NSString *candidate = [dir stringByAppendingPathComponent:candidateName];
			if (![fm fileExistsAtPath:candidate]) {
				dest = candidate;
				break;
			}
		}
	}
	objc_setAssociatedObject(download, &nomiDownloadPathKey, dest, OBJC_ASSOCIATION_COPY_NONATOMIC);
	nomiBrowserDownloadStarted(self.handle, (char *)[dest UTF8String], (char *)[[dest lastPathComponent] UTF8String]);
	completionHandler([NSURL fileURLWithPath:dest]);
}

- (void)downloadDidFinish:(WKDownload *)download API_AVAILABLE(macos(11.3)) {
	NSString *dest = objc_getAssociatedObject(download, &nomiDownloadPathKey);
	long long size = 0;
	if (dest.length > 0) {
		NSDictionary *attrs = [[NSFileManager defaultManager] attributesOfItemAtPath:dest error:nil];
		if (attrs != nil) {
			size = [[attrs objectForKey:NSFileSize] longLongValue];
		}
	}
	const char *path = dest != nil ? [dest UTF8String] : NULL;
	const char *name = dest != nil ? [[dest lastPathComponent] UTF8String] : NULL;
	nomiBrowserDidDownload(self.handle, (char *)path, (char *)name, size, 1, NULL);
}

- (void)download:(WKDownload *)download
	didFailWithError:(NSError *)error
		  resumeData:(NSData *)resumeData API_AVAILABLE(macos(11.3)) {
	NSString *dest = objc_getAssociatedObject(download, &nomiDownloadPathKey);
	const char *path = dest != nil ? [dest UTF8String] : NULL;
	const char *name = dest != nil ? [[dest lastPathComponent] UTF8String] : NULL;
	const char *message = error != nil ? [[error localizedDescription] UTF8String] : NULL;
	nomiBrowserDidDownload(self.handle, (char *)path, (char *)name, 0, 0, (char *)message);
}

// target=_blank / window.open：按内置浏览器导航策略在当前视图里导航，不弹新窗口（弹出来就没法嵌回来了）
- (WKWebView *)webView:(WKWebView *)view
	createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
			   forNavigationAction:(WKNavigationAction *)action
					windowFeatures:(WKWindowFeatures *)features {
	if (action.targetFrame == nil || !action.targetFrame.isMainFrame) {
		NSURL *target = action.request.URL;
		if (nomi_browser_url_allowed(target)) {
			if (action.request != nil) {
				[view loadRequest:action.request];
			} else {
				[view loadRequest:[NSURLRequest requestWithURL:target]];
			}
		}
	}
	return nil;
}

@end

static char nomiDelegateKey;

// 键盘焦点还给对话页面。
//
// 网页子视图拿走键盘焦点之后（用户在里面打过字、点过输入框），藏掉 / 关掉它时 AppKit 把第一响应者
// 交给「下一个可接受焦点的视图」或窗口本身，不会交回对话页面的 WKWebView：对话页面上光标看着还在
// 输入框里，键盘消息却进不去。
//
// 只在第一响应者是这个浏览器子视图（或它里面的内容视图）时才动，对话页面自己的焦点一点不碰。
// 对话页面是 contentView 下面那个不是浏览器子视图的 WKWebView（Wails 把它加在 contentView 里；
// 我们的浏览器子视图也是 WKWebView，靠 nomiDelegateKey 关联对象区分）。contentView 本身是普通
// NSView、不接受第一响应者，不能交给它。找不到对话页面时退回 makeFirstResponder:nil（交给窗口）。
// 只读视图层级、不持有任何对象，不涉及引用计数。
static WKWebView *nomi_chat_webview(NSView *content) {
	for (NSView *sub in [content subviews]) {
		if (![sub isKindOfClass:[WKWebView class]]) continue;
		if (objc_getAssociatedObject(sub, &nomiDelegateKey) != nil) continue;
		return (WKWebView *)sub;
	}
	return nil;
}

static void nomi_release_focus(WKWebView *view) {
	NSWindow *window = [view window];
	if (window == nil) return;
	NSView *content = [window contentView];
	if (content == nil) return;
	id responder = [window firstResponder];
	if (![responder isKindOfClass:[NSView class]]) return;
	if (![(NSView *)responder isDescendantOf:view]) return;
	WKWebView *chat = nomi_chat_webview(content);
	if (chat == nil || ![window makeFirstResponder:chat]) [window makeFirstResponder:nil];
}

void *nomiBrowserCreate(void *nsWindow, int handle, double x, double y, double w, double h, const char *url) {
	NSWindow *window = (__bridge NSWindow *)nsWindow;
	NSView *content = [window contentView];
	if (content == nil) return NULL;

	WKWebViewConfiguration *config = [[WKWebViewConfiguration alloc] init];
	// 和普通浏览器一样共享同一份 cookie / 站点数据（登录态能留住）
	config.websiteDataStore = [WKWebsiteDataStore defaultDataStore];
	// 仅响应用户主动触发的新窗口导航，拦截页面脚本后台自动弹窗
	config.preferences.javaScriptCanOpenWindowsAutomatically = NO;

	NomiBrowserDelegate *delegate = [[NomiBrowserDelegate alloc] init];
	delegate.handle = handle;

	WKWebView *view = [[WKWebView alloc] initWithFrame:NSMakeRect(x, y, w, h) configuration:config];
	[config release];

	// navigationDelegate / UIDelegate 均为弱引用，delegate 由关联对象持有，跟着 view 一起释放
	view.navigationDelegate = delegate;
	view.UIDelegate = delegate;
	objc_setAssociatedObject(view, &nomiDelegateKey, delegate, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
	[delegate release];

	// 位置由我们自己摆（区域来自视图），不跟着 superview 尺寸走
	view.autoresizingMask = NSViewNotSizable;
	// 先藏着：等首次加载完成（或超时）再亮，避免白底闪一下
	[view setHidden:YES];
	[content addSubview:view positioned:NSWindowAbove relativeTo:nil];

	if (url != NULL) {
		NSString *text = [NSString stringWithUTF8String:url];
		NSURL *target = text != nil ? [NSURL URLWithString:text] : nil;
		if (nomi_browser_url_allowed(target)) [view loadRequest:[NSURLRequest requestWithURL:target]];
	}
	return (void *)view;
}

void nomiBrowserSetRegion(void *handle, double x, double y, double w, double h) {
	WKWebView *view = (WKWebView *)handle;
	if (view == nil) return;
	[view setFrame:NSMakeRect(x, y, w, h)];
}

void nomiBrowserSetHidden(void *handle, int hidden) {
	WKWebView *view = (WKWebView *)handle;
	if (view == nil) return;
	// 焦点要在藏之前处理：藏起来时 AppKit 已经把第一响应者挪走，就看不出它原来在浏览器里
	if (hidden != 0) nomi_release_focus(view);
	[view setHidden:hidden != 0];
}

void nomiBrowserLoad(void *handle, const char *url) {
	WKWebView *view = (WKWebView *)handle;
	if (view == nil || url == NULL) return;
	NSString *text = [NSString stringWithUTF8String:url];
	NSURL *target = text != nil ? [NSURL URLWithString:text] : nil;
	if (nomi_browser_url_allowed(target)) [view loadRequest:[NSURLRequest requestWithURL:target]];
}

void nomiBrowserReload(void *handle) {
	WKWebView *view = (WKWebView *)handle;
	if (view == nil) return;
	[view reload];
}

void nomiBrowserClose(void *handle) {
	WKWebView *view = (WKWebView *)handle;
	if (view == nil) return;
	// 同上：移出父视图之前，把焦点还给对话页面
	nomi_release_focus(view);
	[view stopLoading];
	view.navigationDelegate = nil;
	view.UIDelegate = nil;
	objc_setAssociatedObject(view, &nomiDelegateKey, nil, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
	[view removeFromSuperview];
	[view release];
}

// 当前顶层文档 URL（必须在主线程调用）；返回 strdup 拷贝，调用方负责 free。
char *nomiBrowserCopyURL(void *handle) {
	WKWebView *view = (WKWebView *)handle;
	if (view == nil) return NULL;
	NSURL *u = [view URL];
	if (u == nil) return NULL;
	NSString *s = [u absoluteString];
	if (s == nil || s.length == 0) return NULL;
	const char *utf8 = [s UTF8String];
	return utf8 != NULL ? strdup(utf8) : NULL;
}

// 内容区高度：区域坐标（左上原点）转 NSView 坐标（左下原点）要用
double nomiBrowserContentHeight(void *nsWindow) {
	NSWindow *window = (__bridge NSWindow *)nsWindow;
	NSView *content = [window contentView];
	if (content == nil) return 0;
	return NSHeight([content frame]);
}

void nomiBrowserEvaluate(void *handle, const char *script, uintptr_t key) {
    if (handle == NULL || script == NULL) {
        nomiBrowserResult(key, "");
        return;
    }
    WKWebView *view = (WKWebView *)handle;
    NSString *code = [NSString stringWithUTF8String:script];
    if (code == nil) {
        nomiBrowserResult(key, "");
        return;
    }
    [view evaluateJavaScript:code completionHandler:^(id value, NSError *error) {
        NSString *result = !error && [value isKindOfClass:[NSString class]] ? value : @"";
        nomiBrowserResult(key, (char *)[result UTF8String]);
    }];
}
