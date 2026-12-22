//go:build windows

package main

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// onDesktop guards tests that act on the real PC: they open and close Notepad
// and move the volume, then put it back. Set PHONEPAD_DESKTOP=1 to run them.
func onDesktop(t *testing.T) {
	if os.Getenv("PHONEPAD_DESKTOP") == "" {
		t.Skip("set PHONEPAD_DESKTOP=1 to run this on the real desktop")
	}
}

func TestVolumeRoundTrip(t *testing.T) {
	onDesktop(t)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pRoInitialize.Call(1)
	var was, now mediaState
	readVolume(&was)
	if was.Volume < 0 {
		t.Skip("no sound device")
	}
	if windows.NewLazySystemDLL("ntdll.dll").NewProc("wine_get_version").Find() == nil {
		t.Skip("Wine accepts volume changes but ignores them")
	}
	defer applyMedia(mediaCommand{Volume: &was.Volume, Mute: &was.Muted})
	for _, want := range []int{0, 37, 80} {
		applyMedia(mediaCommand{Volume: &want})
		if readVolume(&now); now.Volume != want {
			t.Errorf("volume %d, want %d", now.Volume, want)
		}
	}
	for _, want := range []bool{true, false} {
		applyMedia(mediaCommand{Mute: &want})
		if readVolume(&now); now.Muted != want {
			t.Errorf("muted %v, want %v", now.Muted, want)
		}
	}
}

func TestNowPlayingIsOptional(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pRoInitialize.Call(1)
	m, err := sessionManager()
	t.Log("session manager:", m != nil, err)
	if m != nil {
		var s mediaState
		readNowPlaying(m, &s)
		t.Logf("%+v", s)
	}
}

func TestWindowsFocusAndClose(t *testing.T) {
	onDesktop(t)
	before := map[string]bool{} // never touch a window that was already open
	for _, w := range listWindows() {
		before[w.ID] = true
	}
	var ids []string
	for range 2 {
		cmd := exec.Command(system32("notepad.exe"))
		if cmd.Start() != nil {
			t.Skip("no Notepad")
		}
		defer cmd.Process.Kill()
	}
	for range 50 {
		ids = nil
		for _, w := range listWindows() {
			if !before[w.ID] && strings.Contains(strings.ToLower(w.iconSource), "notepad") && w.App != "" && w.Title != "" {
				ids = append(ids, w.ID)
			}
		}
		if len(ids) >= 2 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(ids) < 2 {
		t.Fatalf("saw %+v", listWindows())
	}
	t.Logf("%+v", listWindows())
	pShowWindowAsync.Call(uintptr(hwnd(ids[1])), windows.SW_MINIMIZE)
	time.Sleep(200 * time.Millisecond)
	for _, id := range []string{ids[0], ids[1], ids[0]} {
		if err := focusWindow(id); err != nil {
			t.Error(err)
		}
	}
	if err := closeWindow(ids[0]); err != nil {
		t.Error(err)
	}
	for range 30 {
		if !windowOpen(ids[0]) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Error("window did not close")
}

func TestIcons(t *testing.T) {
	if png := loadIcon(system32("notepad.exe")); len(png) < 100 {
		t.Errorf("no Notepad icon (%d bytes)", len(png))
	}
	if png := loadIcon(`Z:\missing.exe`); png != nil {
		t.Error("icon for a missing file")
	}
	apps := listApps()
	t.Logf("%d apps", len(apps))
	for _, a := range apps[:min(3, len(apps))] {
		t.Log(a.Name, len(loadIcon(a.ID)))
	}
}

// fakeObject stands in for a WinRT object: methods are looked up by number,
// exactly as Windows does it.
func fakeObject(methods map[int]func(out unsafe.Pointer) uintptr) *comObject {
	o := &comObject{vtbl: &[64]uintptr{}}
	stop := syscall.NewCallback(func(_, _, _ uintptr) uintptr { return 0x80004001 }) // "not implemented"
	for i := range o.vtbl {
		o.vtbl[i] = stop
	}
	for i, fn := range methods {
		o.vtbl[i] = syscall.NewCallback(func(_ uintptr, out unsafe.Pointer) uintptr { return fn(out) })
	}
	return o
}

func returns(o *comObject) func(unsafe.Pointer) uintptr {
	return func(out unsafe.Pointer) uintptr { *(**comObject)(out) = o; return 0 }
}

func number(n int32) func(unsafe.Pointer) uintptr {
	return func(out unsafe.Pointer) uintptr { *(*int32)(out) = n; return 0 }
}

func hstring(s string) func(unsafe.Pointer) uintptr {
	return func(out unsafe.Pointer) uintptr {
		u := windows.StringToUTF16(s)
		r, _, _ := pCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(out))
		return r
	}
}

// fakeAsync finishes after two "still running" answers.
func fakeAsync(result *comObject) *comObject {
	asked := int32(0)
	info := fakeObject(map[int]func(unsafe.Pointer) uintptr{7: func(out unsafe.Pointer) uintptr {
		asked++
		*(*int32)(out) = map[bool]int32{true: 1}[asked > 2]
		return 0
	}})
	op := fakeObject(map[int]func(unsafe.Pointer) uintptr{8: returns(result)})
	op.vtbl[0] = syscall.NewCallback(func(_, _ uintptr, out **comObject) uintptr { *out = info; return 0 })
	return op
}

func TestNowPlaying(t *testing.T) {
	props := fakeObject(map[int]func(unsafe.Pointer) uintptr{6: hstring(" Für Elise ♪ "), 9: hstring("Beethoven")})
	info := fakeObject(map[int]func(unsafe.Pointer) uintptr{7: number(4)})
	session := fakeObject(map[int]func(unsafe.Pointer) uintptr{7: returns(fakeAsync(props)), 9: returns(info)})
	var s mediaState
	readNowPlaying(fakeObject(map[int]func(unsafe.Pointer) uintptr{6: returns(session)}), &s)
	if want := (mediaState{Title: "Für Elise ♪", Artist: "Beethoven", Playing: true}); s != want {
		t.Errorf("got %+v", s)
	}
	s = mediaState{}
	readNowPlaying(fakeObject(map[int]func(unsafe.Pointer) uintptr{6: returns(nil)}), &s)
	if s != (mediaState{}) {
		t.Errorf("nothing playing, got %+v", s)
	}
}
