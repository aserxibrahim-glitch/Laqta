// Package com أدوات صغيرة لاستدعاء واجهات COM في ويندوز مباشرة بدون مكتبات خارجية.
package com

import (
	"fmt"
	"syscall"
	"unsafe"
)

type GUID struct {
	A    uint32
	B, C uint16
	D    [8]byte
}

var (
	ole32            = syscall.NewLazyDLL("ole32.dll")
	coInitializeEx   = ole32.NewProc("CoInitializeEx")
	coUninitialize   = ole32.NewProc("CoUninitialize")
	coCreateInstance = ole32.NewProc("CoCreateInstance")
	coTaskMemFree    = ole32.NewProc("CoTaskMemFree")
)

const (
	STA = 2
	MTA = 0
)

// Init يجهّز COM للـ thread الحالي (لازم runtime.LockOSThread قبله).
func Init(mode uintptr) { coInitializeEx.Call(0, mode) }
func Uninit()           { coUninitialize.Call() }

func Create(clsid, iid *GUID) (uintptr, error) {
	var obj uintptr
	hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(clsid)), 0, 23,
		uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&obj)))
	if Failed(hr) {
		return 0, Err("CoCreateInstance", hr)
	}
	return obj, nil
}

// Call يستدعي الدالة رقم idx من جدول الكائن.
//
//go:uintptrescapes
func Call(obj uintptr, idx int, args ...uintptr) uintptr {
	vt := *(*uintptr)(ptr(obj))
	fn := *(*uintptr)(ptr(vt + uintptr(idx)*unsafe.Sizeof(vt)))
	all := make([]uintptr, 0, 12)
	all = append(all, obj)
	all = append(all, args...)
	r, _, _ := syscall.SyscallN(fn, all...)
	return r
}

func Release(obj *uintptr) {
	if *obj != 0 {
		Call(*obj, 2)
		*obj = 0
	}
}

func Query(obj uintptr, iid *GUID) uintptr {
	var out uintptr
	if Failed(Call(obj, 0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))) {
		return 0
	}
	return out
}

func Failed(hr uintptr) bool { return int32(hr) < 0 }

func Err(what string, hr uintptr) error { return fmt.Errorf("%s: 0x%08X", what, uint32(hr)) }

// TakeString يقرأ نص UTF-16 خصّصه COM ثم يحرّر ذاكرته.
func TakeString(p uintptr) string {
	if p == 0 {
		return ""
	}
	s := String(p)
	coTaskMemFree.Call(p)
	return s
}

func String(p uintptr) string {
	if p == 0 {
		return ""
	}
	var u []uint16
	for i := uintptr(0); i < 32768; i++ {
		c := *(*uint16)(ptr(p + i*2))
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return syscall.UTF16ToString(u)
}

// Ptr يحوّل عنوان ذاكرة نظام (خارج ذاكرة Go) إلى مؤشر.
func Ptr(p uintptr) unsafe.Pointer { return ptr(p) }

func ptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }
