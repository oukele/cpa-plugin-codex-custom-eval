//go:build cshared && (darwin || linux)

package main

/*
#cgo linux CFLAGS: -D_GNU_SOURCE
#cgo linux LDFLAGS: -ldl
#include <dlfcn.h>
#include <stddef.h>

static const char *library_path(void) {
	static char anchor;
	Dl_info info;
	return dladdr(&anchor, &info) ? info.dli_fname : NULL;
}
*/
import "C"

// 用本动态库内的静态变量定位文件，避免取到 CPA 主程序或其他版本的路径。
func libraryPath() string {
	return C.GoString(C.library_path())
}
