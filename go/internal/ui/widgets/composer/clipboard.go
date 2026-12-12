//go:build darwin && skia

package composer

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#include <string.h>

static char *paste(int *isImage) {
 @autoreleasepool {
   NSPasteboard *board = NSPasteboard.generalPasteboard;
   NSData *image = [board dataForType:NSPasteboardTypePNG];
   if (!image) {
     NSData *tiff = [board dataForType:NSPasteboardTypeTIFF];
     if (tiff) image = [[NSBitmapImageRep imageRepWithData:tiff]
         representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
   }
   *isImage = image != nil;
   NSString *value = image ? [image base64EncodedStringWithOptions:0]
                           : [board stringForType:NSPasteboardTypeString];
   return value ? strdup(value.UTF8String) : NULL;
 }
}
*/
import "C"

import (
	"unsafe"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// Read the local pasteboard only on an explicit Command-V keypress.
// Bracketed paste already carries the user's text (including remote text).
func (e *editor) pasteClipboard() {
	var isImage C.int
	data := C.paste(&isImage)
	if data == nil {
		return
	}
	defer C.free(unsafe.Pointer(data))
	value := C.GoString(data)
	if isImage != 0 {
		e.chat.Composer.Paste([]p.PromptImage{{MimeType: "image/png", Data: value}})
		return
	}
	e.insert(value, false)
}
