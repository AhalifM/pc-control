package main

import (
	"errors"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func hidden(c *exec.Cmd) *exec.Cmd {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return c
}

func guid(s string) *windows.GUID {
	g, err := windows.GUIDFromString("{" + s + "}")
	if err != nil {
		panic(err)
	}
	return &g
}

var (
	clsidDeviceEnumerator = guid("bcde0395-e52f-467c-8e3d-c4579291692e")
	iidDeviceEnumerator   = guid("a95664d2-9614-4f35-a746-de8db63617e6")
	iidEndpointVolume     = guid("5cdf2c82-841e-4546-9722-0cf74078229a")
	iidSessionStatics     = guid("2050c4ee-11a0-57de-aed7-c97c70338245")
	iidAsyncInfo          = guid("00000036-0000-0000-c000-000000000046")
)

// endpointVolume returns the volume control of whichever speakers are the
// default right now, so plugging in headphones just works.
func endpointVolume() (*comObject, error) {
	var enum *comObject
	r, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(clsidDeviceEnumerator)), 0, 1,
		uintptr(unsafe.Pointer(iidDeviceEnumerator)), uintptr(unsafe.Pointer(&enum)))
	if err := check(r); err != nil {
		return nil, err
	}
	defer enum.release()
	var dev *comObject
	if err := enum.call(4, 0, 1, uintptr(unsafe.Pointer(&dev))); err != nil { // GetDefaultAudioEndpoint(render, multimedia)
		return nil, err
	}
	defer dev.release()
	var vol *comObject
	err := dev.call(3, uintptr(unsafe.Pointer(iidEndpointVolume)), 1, 0, uintptr(unsafe.Pointer(&vol))) // Activate
	return vol, err
}

func readVolume(s *mediaState) {
	s.Volume = -1
	v, err := endpointVolume()
	if err != nil {
		return
	}
	defer v.release()
	var level float32
	var mute int32
	if v.call(9, uintptr(unsafe.Pointer(&level))) != nil { // GetMasterVolumeLevelScalar
		return
	}
	v.call(15, uintptr(unsafe.Pointer(&mute))) // GetMute
	s.Volume, s.Muted = int(math.Round(float64(level)*100)), mute != 0
}

func applyMedia(c mediaCommand) {
	v, err := endpointVolume()
	if err != nil {
		return
	}
	defer v.release()
	if c.Volume != nil {
		v.call(7, floatArg(float32(max(0, min(100, *c.Volume)))/100), 0) // SetMasterVolumeLevelScalar
	}
	if c.Mute != nil {
		var m uintptr
		if *c.Mute {
			m = 1
		}
		v.call(14, m, 0) // SetMute
	}
}

// await waits for a WinRT async operation and returns its result object.
func await(op *comObject) (*comObject, error) {
	defer op.release()
	info, err := op.query(iidAsyncInfo)
	if err != nil {
		return nil, err
	}
	defer info.release()
	for range 100 {
		var status int32
		if err := info.call(7, uintptr(unsafe.Pointer(&status))); err != nil {
			return nil, err
		}
		switch status {
		case 0:
			time.Sleep(10 * time.Millisecond)
		case 1:
			return op.get(8) // GetResults
		default:
			return nil, errors.New("operation failed")
		}
	}
	return nil, errors.New("timed out")
}

func sessionManager() (*comObject, error) {
	f, err := activationFactory("Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager", iidSessionStatics)
	if err != nil {
		return nil, err
	}
	defer f.release()
	op, err := f.get(6) // RequestAsync
	if err != nil || op == nil {
		return nil, errors.Join(err, errors.New("no media sessions"))
	}
	return await(op)
}

func readNowPlaying(manager *comObject, s *mediaState) {
	session, err := manager.get(6) // GetCurrentSession; null when nothing is playing
	if err != nil || session == nil {
		return
	}
	defer session.release()
	if info, err := session.get(9); err == nil && info != nil { // GetPlaybackInfo
		var status int32
		if info.call(7, uintptr(unsafe.Pointer(&status))) == nil {
			s.Playing = status == 4
		}
		info.release()
	}
	op, err := session.get(7) // TryGetMediaPropertiesAsync
	if err != nil || op == nil {
		return
	}
	props, err := await(op)
	if err != nil || props == nil {
		return
	}
	defer props.release()
	s.Title, s.Artist = strings.TrimSpace(props.text(6)), strings.TrimSpace(props.text(9))
}

func runMediaHelper() {
	runtime.LockOSThread()
	if pRoInitialize.Find() == nil {
		pRoInitialize.Call(1) // multithreaded
	} else {
		windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	}
	manager, _ := sessionManager() // needs Windows 10 1809 or later; the title is optional
	mediaHelper(os.Stdin, os.Stdout, func() mediaState {
		var s mediaState
		readVolume(&s)
		if manager != nil {
			readNowPlaying(manager, &s)
		}
		return s
	}, applyMedia)
}
