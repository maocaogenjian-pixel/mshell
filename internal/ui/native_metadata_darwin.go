//go:build darwin

package ui

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework AppKit

#include <stdlib.h>
#include <Foundation/Foundation.h>
#include <AppKit/AppKit.h>

static NSInteger s_iconClickCount = 0;
static NSTimeInterval s_lastClickTime = 0;
static id s_eventMonitor = nil;

static void mshellSetupAboutPanelEasterEgg(void) {
	if (s_eventMonitor != nil) return;
	s_eventMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskLeftMouseDown handler:^NSEvent *(NSEvent *event) {
		NSWindow *win = event.window;
		if (!win || !win.contentView) return event;

		NSStackView *stack = nil;
		for (NSView *v in win.contentView.subviews) {
			if ([v isKindOfClass:[NSStackView class]]) {
				stack = (NSStackView *)v;
				break;
			}
		}
		if (!stack || stack.arrangedSubviews.count < 3) return event;

		NSView *v0 = stack.arrangedSubviews[0];
		NSView *v1 = stack.arrangedSubviews[1];
		NSView *v2 = stack.arrangedSubviews[2];

		if (![v0 isKindOfClass:[NSImageView class]]) return event;
		if (![v1 isKindOfClass:[NSTextField class]]) return event;
		if (![v2 isKindOfClass:[NSTextField class]]) return event;

		NSImageView *iv = (NSImageView *)v0;
		NSRect ivRect = [iv convertRect:iv.bounds toView:nil];
		if (NSPointInRect(event.locationInWindow, ivRect)) {
			NSTimeInterval now = [NSDate timeIntervalSinceReferenceDate];
			if (now - s_lastClickTime > 2.5) {
				s_iconClickCount = 1;
			} else {
				s_iconClickCount++;
			}
			s_lastClickTime = now;

			if (s_iconClickCount >= 6) {
				NSTextField *existing = [win.contentView viewWithTag:996];
				if (!existing) {
					NSTextField *copyright = [NSTextField labelWithString:@"Copyright © 2026 MShell. All rights reserved."];
					copyright.tag = 996;
					copyright.font = [NSFont systemFontOfSize:11];
					copyright.textColor = [NSColor secondaryLabelColor];
					copyright.alignment = NSTextAlignmentCenter;
					[stack insertArrangedSubview:copyright atIndex:3];
					[win layoutIfNeeded];

					[[NSNotificationCenter defaultCenter] addObserverForName:NSWindowWillCloseNotification
																	  object:win
																	   queue:[NSOperationQueue mainQueue]
																  usingBlock:^(NSNotification *note) {
						s_iconClickCount = 0;
						NSTextField *tagView = [win.contentView viewWithTag:996];
						if (tagView) {
							[tagView removeFromSuperview];
							[win layoutIfNeeded];
						}
					}];
				}
			}
		}
		return event;
	}];
}

static void mshellSetNativeMetadata(const char *name, const char *version) {
	@autoreleasepool {
		NSMutableDictionary *info = (NSMutableDictionary *)[[NSBundle mainBundle] infoDictionary];
		NSString *appName = [NSString stringWithUTF8String:name];
		[info setObject:appName forKey:@"CFBundleName"];
		[info setObject:appName forKey:@"CFBundleDisplayName"];
		[info setObject:[NSString stringWithUTF8String:version] forKey:@"CFBundleShortVersionString"];
		[info removeObjectForKey:@"CFBundleVersion"];
		mshellSetupAboutPanelEasterEgg();
	}
}
*/
import "C"

import "unsafe"

func setNativeAppMetadata(name, version string) {
	cName := C.CString(name)
	cVersion := C.CString(version)
	defer C.free(unsafe.Pointer(cName))
	defer C.free(unsafe.Pointer(cVersion))
	C.mshellSetNativeMetadata(cName, cVersion)
}
