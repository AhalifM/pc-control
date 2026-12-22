package main

import (
	"fmt"
	"math"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Just enough COM to reach the few Windows interfaces that have no plain
// function: a call is "method number n in the object's table".

type comObject struct{ vtbl *[64]uintptr }

var (
	ole32   = windows.NewLazySystemDLL("ole32.dll")
	combase = windows.NewLazySystemDLL("combase.dll")

	pCoCreateInstance       = ole32.NewProc("CoCreateInstance")
	pRoInitialize           = combase.NewProc("RoInitialize")
	pRoGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	pCreateString           = combase.NewProc("WindowsCreateString")
	pDeleteString           = combase.NewProc("WindowsDeleteString")
	pStringBuffer           = combase.NewProc("WindowsGetStringRawBuffer")
)

type hresult uint32

func (h hresult) Error() string { return fmt.Sprintf("HRESULT %#08x", uint32(h)) }

func check(r uintptr) error {
	if int32(r) < 0 {
		return hresult(uint32(r))
	}
	return nil
}

// call keeps every pointer argument alive and in place until it returns.
//
//go:uintptrescapes
func (o *comObject) call(slot int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.vtbl[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return check(r)
}

func (o *comObject) release() {
	if o != nil {
		syscall.SyscallN(o.vtbl[2], uintptr(unsafe.Pointer(o)))
	}
}

func (o *comObject) query(iid *windows.GUID) (*comObject, error) {
	var out *comObject
	err := o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, err
}

// get calls a method whose only parameter returns another object.
func (o *comObject) get(slot int) (*comObject, error) {
	var out *comObject
	err := o.call(slot, uintptr(unsafe.Pointer(&out)))
	return out, err
}

// text calls a method whose only parameter returns a WinRT string.
func (o *comObject) text(slot int) string {
	var h uintptr
	if o.call(slot, uintptr(unsafe.Pointer(&h))) != nil || h == 0 {
		return ""
	}
	defer pDeleteString.Call(h)
	var n uint32
	p, _, _ := pStringBuffer.Call(h, uintptr(unsafe.Pointer(&n)))
	if p == 0 || n == 0 {
		return ""
	}
	buf := make([]uint16, n)
	pRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), p, uintptr(n)*2)
	return windows.UTF16ToString(buf)
}

func activationFactory(class string, iid *windows.GUID) (*comObject, error) {
	if err := pRoGetActivationFactory.Find(); err != nil {
		return nil, err
	}
	u := windows.StringToUTF16(class)
	var name uintptr
	r, _, _ := pCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&name)))
	if err := check(r); err != nil {
		return nil, err
	}
	defer pDeleteString.Call(name)
	var out *comObject
	r, _, _ = pRoGetActivationFactory.Call(name, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, check(r)
}

// floatArg passes a 32-bit float. Go copies the first four arguments into the
// floating-point registers too, which is where Windows looks for it.
func floatArg(f float32) uintptr { return uintptr(math.Float32bits(f)) }
