//go:build cshared && windows

package main

/*
#include <windows.h>

static DWORD library_path(WCHAR *path, DWORD capacity) {
	static WCHAR anchor;
	HMODULE module;
	DWORD flags = GET_MODULE_HANDLE_EX_FLAG_FROM_ADDRESS | GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT;
	if (!GetModuleHandleExW(flags, &anchor, &module)) {
		return 0;
	}
	return GetModuleFileNameW(module, path, capacity);
}
*/
import "C"

import (
	"syscall"
	"unsafe"
)

// 使用宽字符路径支持中文目录。截断时交给题库路径校验报告错误。
func libraryPath() string {
	buf := make([]uint16, 32768)
	n := C.library_path((*C.WCHAR)(unsafe.Pointer(&buf[0])), C.DWORD(len(buf)))
	if n == 0 || int(n) >= len(buf) {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}
