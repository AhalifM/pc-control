package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pPropVariantClear = ole32.NewProc("PropVariantClear")

	// Windows has no documented way to change the default output. This is what
	// its own sound settings use, unchanged since Windows 7.
	clsidPolicy = guid("870af99c-171d-4f9e-af0d-e63df40c2bc9")
	iidPolicy   = guid("f8679f50-850a-41cf-9c72-430f290290c8")
)

func create(clsid, iid *windows.GUID) (o *comObject, err error) {
	r, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(clsid)), 0, 1|4, // in this process or a local one
		uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&o)))
	return o, check(r)
}

func withCOM(fn func() error) error {
	runtime.LockOSThread() // COM belongs to a thread
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err == nil || err == syscall.Errno(1) { // 1: already on
		defer windows.CoUninitialize()
	}
	return fn()
}

func outputID(dev *comObject) (string, error) {
	var p *uint16
	if err := dev.call(5, uintptr(unsafe.Pointer(&p))); err != nil {
		return "", err
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(p))
	return windows.UTF16PtrToString(p), nil
}

// outputName is the name Windows shows, such as "Speakers (Realtek Audio)".
func outputName(dev *comObject) (string, error) {
	var props *comObject
	if err := dev.call(4, 0, uintptr(unsafe.Pointer(&props))); err != nil { // read only
		return "", err
	}
	defer props.release()
	key := struct {
		set windows.GUID
		id  uint32
	}{windows.GUID{Data1: 0xA45C254E, Data2: 0xDF1C, Data3: 0x4EFD, Data4: [8]byte{0x80, 0x20, 0x67, 0xD1, 0x46, 0xA8, 0x50, 0xE0}}, 14}
	var val struct { // PROPVARIANT
		kind uint16
		_    [3]uint16
		text *uint16
		_    uintptr
	}
	if err := props.call(5, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&val))); err != nil {
		return "", err
	}
	defer pPropVariantClear.Call(uintptr(unsafe.Pointer(&val)))
	if val.kind != 31 || val.text == nil { // VT_LPWSTR
		return "", fmt.Errorf("device name has type %d", val.kind)
	}
	return windows.UTF16PtrToString(val.text), nil
}

// defaultOutput is empty when nothing is connected.
func defaultOutput(devices *comObject, role uintptr) string {
	var dev *comObject
	if devices.call(4, 0, role, uintptr(unsafe.Pointer(&dev))) != nil {
		return ""
	}
	defer dev.release()
	id, _ := outputID(dev)
	return id
}

// soundOutputs lists what is connected now, as Windows' own picker does.
func soundOutputs() (list []output, err error) {
	list = []output{}
	err = withCOM(func() error {
		devices, err := create(clsidDeviceEnumerator, iidDeviceEnumerator)
		if err != nil {
			return err
		}
		defer devices.release()
		now := defaultOutput(devices, 1) // for music and video
		var found *comObject
		if err := devices.call(3, 0, 1, uintptr(unsafe.Pointer(&found))); err != nil { // outputs, active
			return err
		}
		defer found.release()
		var n uint32
		if err := found.call(3, uintptr(unsafe.Pointer(&n))); err != nil {
			return err
		}
		for i := range n {
			var dev *comObject
			if found.call(4, uintptr(i), uintptr(unsafe.Pointer(&dev))) != nil {
				continue // unplugged just now
			}
			id, err := outputID(dev)
			if err == nil {
				name, err := outputName(dev)
				if err != nil {
					name = "Unnamed output"
				}
				list = append(list, output{ID: id, Name: name, On: id == now})
			}
			dev.release()
		}
		return nil
	})
	return
}

// useSoundOutput moves everything there: system sounds, media and calls.
func useSoundOutput(id string) error {
	name, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return err
	}
	return withCOM(func() error {
		policy, err := create(clsidPolicy, iidPolicy)
		if err != nil {
			return err
		}
		defer policy.release()
		for role := range uintptr(3) {
			if err := policy.call(13, uintptr(unsafe.Pointer(name)), role); err != nil {
				return err
			}
		}
		return nil
	})
}
