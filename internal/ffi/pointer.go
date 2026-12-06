package ffi

import "unsafe"

// ForeignPointer reinterprets the address of non-Go-heap memory as a pointer; the collector never moves or frees it.
func ForeignPointer(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}
