//go:build darwin

package ui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation

#include <stdlib.h>
#include <Foundation/Foundation.h>

static void mshellSetNativeMetadata(const char *name, const char *version) {
	@autoreleasepool {
		NSMutableDictionary *info = (NSMutableDictionary *)[[NSBundle mainBundle] infoDictionary];
		NSString *appName = [NSString stringWithUTF8String:name];
		[info setObject:appName forKey:@"CFBundleName"];
		[info setObject:appName forKey:@"CFBundleDisplayName"];
		[info setObject:[NSString stringWithUTF8String:version] forKey:@"CFBundleShortVersionString"];
		[info removeObjectForKey:@"CFBundleVersion"];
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
