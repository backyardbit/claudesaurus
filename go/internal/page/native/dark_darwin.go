//go:build native && skia && darwin && cgo

package native

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>

// AppleInterfaceStyle is "Dark" while macOS is in dark mode, including under Auto. Reading it
// needs no main thread, unlike NSApp.effectiveAppearance.
static int claudesaurusSystemDark(void) {
	@autoreleasepool {
		NSString *style = [[NSUserDefaults standardUserDefaults] stringForKey:@"AppleInterfaceStyle"];
		return style != nil && [style caseInsensitiveCompare:@"Dark"] == NSOrderedSame;
	}
}
*/
import "C"

func init() { systemDark = func() bool { return C.claudesaurusSystemDark() != 0 } }
