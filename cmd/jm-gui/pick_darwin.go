package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <stdlib.h>
#include <string.h>

// pickFolders runs the system's folder panel and returns the chosen paths as
// a JSON array, or NULL when cancelled. Not on the main thread.
static char *pickFolders(const char *message) {
	__block char *out = NULL;
	NSString *msg = [NSString stringWithUTF8String:message];
	dispatch_sync(dispatch_get_main_queue(), ^{
		@autoreleasepool {
			NSOpenPanel *p = [NSOpenPanel openPanel];
			p.message = msg;
			p.canChooseFiles = NO;
			p.canChooseDirectories = YES;
			p.allowsMultipleSelection = YES;
			if ([p runModal] == NSModalResponseOK) {
				NSMutableArray *paths = [NSMutableArray array];
				for (NSURL *u in p.URLs) [paths addObject:u.path];
				NSData *d = [NSJSONSerialization dataWithJSONObject:paths options:0 error:nil];
				if (d != nil) out = strndup(d.bytes, d.length);
			}
		}
	});
	return out;
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"unsafe"
)

// pickFolders lets the user choose folders. Wails can only choose one.
func pickFolders(_ context.Context, title string) ([]string, error) {
	msg := C.CString(title)
	defer C.free(unsafe.Pointer(msg))
	res := C.pickFolders(msg)
	if res == nil {
		return nil, nil
	}
	defer C.free(unsafe.Pointer(res))
	var out []string
	return out, json.Unmarshal([]byte(C.GoString(res)), &out)
}
