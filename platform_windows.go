package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	powrprof = windows.NewLazySystemDLL("powrprof.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")

	pSendInput        = user32.NewProc("SendInput")
	pGetCursorPos     = user32.NewProc("GetCursorPos")
	pGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	pVkKeyScan        = user32.NewProc("VkKeyScanW")
	pMapVirtualKey    = user32.NewProc("MapVirtualKeyW")
	pLockWorkStation  = user32.NewProc("LockWorkStation")
	pPostMessage      = user32.NewProc("PostMessageW")
	pOpenClipboard    = user32.NewProc("OpenClipboard")
	pCloseClipboard   = user32.NewProc("CloseClipboard")
	pEmptyClipboard   = user32.NewProc("EmptyClipboard")
	pGetClipboardData = user32.NewProc("GetClipboardData")
	pSetClipboardData = user32.NewProc("SetClipboardData")
	pGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	pGlobalFree       = kernel32.NewProc("GlobalFree")
	pGlobalLock       = kernel32.NewProc("GlobalLock")
	pGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	pGlobalSize       = kernel32.NewProc("GlobalSize")
	pRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")
	pSetSuspendState  = powrprof.NewProc("SetSuspendState")
	pShellExecuteEx   = shell32.NewProc("ShellExecuteExW")
)

// ---- Input ----

const (
	inputMouse    = 0
	inputKeyboard = 1

	mouseMove   = 0x0001
	mouseWheel  = 0x0800
	mouseHWheel = 0x1000
	mouseAbs    = 0x8000 | 0x4000 // across every screen

	keyExtended = 0x0001
	keyUp       = 0x0002
	keyUnicode  = 0x0004
)

// These two mirror the 64-bit layout of the Win32 INPUT union (40 bytes).
type mouseInput struct {
	kind                   uint32
	_                      uint32
	dx, dy                 int32
	data, flags, time, pad uint32
	extra                  uintptr
}

type keyInput struct {
	kind        uint32
	_           uint32
	vk, scan    uint16
	flags, time uint32
	_           uint32
	extra       uintptr
	_           [8]byte
}

func sendInput(first unsafe.Pointer, n int, size uintptr) error {
	sent, _, err := pSendInput.Call(uintptr(n), uintptr(first), size)
	if int(sent) != n {
		return fmt.Errorf("SendInput: %w", err)
	}
	return nil
}

func sendMouse(in mouseInput) error {
	in.kind = inputMouse
	return sendInput(unsafe.Pointer(&in), 1, unsafe.Sizeof(in))
}

func sendKeys(in []keyInput) error {
	if len(in) == 0 {
		return nil
	}
	return sendInput(unsafe.Pointer(&in[0]), len(in), unsafe.Sizeof(in[0]))
}

type winInjector struct{}

func newInjector() injector { return winInjector{} }

func (winInjector) Move(dx, dy int) error {
	return sendMouse(mouseInput{dx: int32(dx), dy: int32(dy), flags: mouseMove})
}

func metric(i int) int {
	v, _, _ := pGetSystemMetrics.Call(uintptr(i))
	return int(int32(v))
}

func (winInjector) Width() int { return metric(0) }

func (winInjector) Glide(dx, dy int) error {
	var p struct{ x, y int32 }
	if ok, _, err := pGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
		return fmt.Errorf("GetCursorPos: %w", err)
	}
	return sendMouse(mouseInput{
		dx:    absolute(int(p.x)+dx, metric(76), metric(78)),
		dy:    absolute(int(p.y)+dy, metric(77), metric(79)),
		flags: mouseMove | mouseAbs,
	})
}

// absolute turns a pixel into the 0-65535 scale SendInput uses. Windows rounds
// down on the way back, so this rounds up to land on the same pixel.
func absolute(v, origin, size int) int32 {
	size = max(size, 1)
	v = max(0, min(size-1, v-origin))
	return int32((v*65536 + size - 1) / size)
}

func (winInjector) Wheel(dx, dy int) error {
	var err error
	if dy != 0 {
		err = sendMouse(mouseInput{data: uint32(int32(dy)), flags: mouseWheel})
	}
	if dx != 0 {
		err = errors.Join(err, sendMouse(mouseInput{data: uint32(int32(dx)), flags: mouseHWheel}))
	}
	return err
}

func (winInjector) Button(name string, down bool) error {
	flags := map[string][2]uint32{"left": {0x02, 0x04}, "right": {0x08, 0x10}, "middle": {0x20, 0x40}}
	f, ok := flags[name]
	if !ok {
		return errUnknownKey
	}
	if down {
		return sendMouse(mouseInput{flags: f[0]})
	}
	return sendMouse(mouseInput{flags: f[1]})
}

var vkeys = map[string]uint16{
	"backspace": 0x08, "tab": 0x09, "enter": 0x0D, "shift": 0x10, "ctrl": 0x11, "alt": 0x12,
	"capslock": 0x14, "esc": 0x1B, "space": 0x20, "f1": 0x70, "f2": 0x71, "f3": 0x72, "f4": 0x73,
	"f5": 0x74, "f6": 0x75, "f7": 0x76, "f8": 0x77, "f9": 0x78, "f10": 0x79, "f11": 0x7A, "f12": 0x7B,
}

// Keys that share a scan code with the number pad need the extended flag.
var extendedKeys = map[string]uint16{
	"pageup": 0x21, "pagedown": 0x22, "end": 0x23, "home": 0x24,
	"left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28,
	"printscreen": 0x2C, "insert": 0x2D, "delete": 0x2E, "win": 0x5B, "menu": 0x5D,
	"mute": 0xAD, "volumedown": 0xAE, "volumeup": 0xAF,
	"next": 0xB0, "previous": 0xB1, "stop": 0xB2, "playpause": 0xB3,
}

func keyEvent(vk uint16, down, extended bool) keyInput {
	scan, _, _ := pMapVirtualKey.Call(uintptr(vk), 0)
	in := keyInput{kind: inputKeyboard, vk: vk, scan: uint16(scan)}
	if extended {
		in.flags |= keyExtended
	}
	if !down {
		in.flags |= keyUp
	}
	return in
}

func (winInjector) Key(name string, down bool) error {
	if vk, ok := vkeys[name]; ok {
		return sendKeys([]keyInput{keyEvent(vk, down, false)})
	}
	if vk, ok := extendedKeys[name]; ok {
		return sendKeys([]keyInput{keyEvent(vk, down, true)})
	}
	u := utf16.Encode([]rune(name))
	if len(u) != 1 {
		return errUnknownKey
	}
	// A character: ask which physical key types it on this PC's layout.
	r, _, _ := pVkKeyScan.Call(uintptr(u[0]))
	if int16(r) == -1 {
		if !down {
			return nil
		}
		return winInjector{}.Text(name)
	}
	ev := []keyInput{keyEvent(uint16(r&0xFF), down, false)}
	if r&0x100 != 0 { // needs Shift
		shift := keyEvent(vkeys["shift"], down, false)
		if down {
			ev = append([]keyInput{shift}, ev...)
		} else {
			ev = append(ev, shift)
		}
	}
	return sendKeys(ev)
}

func (winInjector) Text(s string) error {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var ev []keyInput
	for _, u := range utf16.Encode([]rune(s)) {
		switch u {
		case '\n', '\r':
			ev = append(ev, keyEvent(vkeys["enter"], true, false), keyEvent(vkeys["enter"], false, false))
		case '\t':
			ev = append(ev, keyEvent(vkeys["tab"], true, false), keyEvent(vkeys["tab"], false, false))
		default:
			ev = append(ev, keyInput{kind: inputKeyboard, scan: u, flags: keyUnicode},
				keyInput{kind: inputKeyboard, scan: u, flags: keyUnicode | keyUp})
		}
	}
	// Long text goes in pieces so slower apps don't drop characters.
	const piece = 128
	for len(ev) > 0 {
		n := min(piece, len(ev))
		if err := sendKeys(ev[:n]); err != nil {
			return err
		}
		if ev = ev[n:]; len(ev) > 0 {
			time.Sleep(8 * time.Millisecond)
		}
	}
	return nil
}

// ---- Clipboard ----

const cfUnicodeText = 13

func withClipboard(fn func() error) error {
	// The clipboard belongs to the thread that opened it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for range 20 {
		if ok, _, _ := pOpenClipboard.Call(0); ok != 0 {
			defer pCloseClipboard.Call()
			return fn()
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errors.New("Another program is using the PC clipboard. Try again.")
}

func clipboardGet() (text string, err error) {
	err = withClipboard(func() error {
		h, _, _ := pGetClipboardData.Call(cfUnicodeText)
		if h == 0 {
			return errors.New("There's no text on the PC clipboard.")
		}
		p, _, _ := pGlobalLock.Call(h)
		if p == 0 {
			return errors.New("Couldn't read the PC clipboard.")
		}
		defer pGlobalUnlock.Call(h)
		size, _, _ := pGlobalSize.Call(h)
		buf := make([]uint16, min(int(size/2), maxText*5))
		if len(buf) > 0 {
			pRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), p, uintptr(len(buf)*2))
		}
		text = windows.UTF16ToString(buf)
		return nil
	})
	return
}

func clipboardSet(s string) error {
	buf := append(utf16.Encode([]rune(strings.ReplaceAll(s, "\n", "\r\n"))), 0)
	failed := errors.New("Couldn't write to the PC clipboard.")
	return withClipboard(func() error {
		h, _, _ := pGlobalAlloc.Call(0x0002, uintptr(len(buf)*2)) // GMEM_MOVEABLE
		if h == 0 {
			return failed
		}
		p, _, _ := pGlobalLock.Call(h)
		if p == 0 {
			pGlobalFree.Call(h)
			return failed
		}
		pRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2))
		pGlobalUnlock.Call(h)
		pEmptyClipboard.Call()
		if ok, _, _ := pSetClipboardData.Call(cfUnicodeText, h); ok == 0 {
			pGlobalFree.Call(h)
			return failed
		}
		return nil // Windows owns the memory now
	})
}

// ---- System ----

func openURL(u string) error {
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(u), nil, nil, windows.SW_SHOWNORMAL)
}

// installedApps lists what the Start menu can open, Store apps included.
func installedApps() ([]app, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, system32(`WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command",
		"[Console]::OutputEncoding = [Text.Encoding]::UTF8; ConvertTo-Json -Compress -InputObject @(Get-StartApps | Select-Object Name, AppID)")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var found []struct{ Name, AppID string }
	if err := json.Unmarshal(bytes.TrimPrefix(out, []byte("\xef\xbb\xbf")), &found); err != nil {
		return nil, err
	}
	list := []app{}
	for _, f := range found {
		if f.AppID != "" && !strings.Contains(strings.ToLower(f.Name), "uninstall") {
			list = append(list, app{ID: f.AppID, Name: f.Name})
		}
	}
	sort.Slice(list, func(a, b int) bool { return strings.ToLower(list[a].Name) < strings.ToLower(list[b].Name) })
	return list, nil
}

// openApp starts an app, or brings it forward if it only runs once.
func openApp(id string) error {
	runtime.LockOSThread() // the shell needs COM, which belongs to a thread
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE) == nil {
		defer windows.CoUninitialize()
	}
	// Unlike openURL, this never shows an error box that would wait for a click.
	in := struct {
		size, mask              uint32
		hwnd                    uintptr
		verb, file, params, dir *uint16
		show                    int32
		inst, idList            uintptr
		class                   *uint16
		classKey                uintptr
		hotKey                  uint32
		icon, process           uintptr
	}{mask: 0x100 | 0x400, file: windows.StringToUTF16Ptr(`shell:AppsFolder\` + id), show: windows.SW_SHOWNORMAL} // NOASYNC, NO_UI
	in.size = uint32(unsafe.Sizeof(in))
	if ok, _, err := pShellExecuteEx.Call(uintptr(unsafe.Pointer(&in))); ok == 0 {
		return fmt.Errorf("ShellExecuteEx: %w", err)
	}
	return nil
}

func system32(exe string) string {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		dir = `C:\Windows\System32`
	}
	return filepath.Join(dir, exe)
}

func shutdownCmd(args ...string) error {
	cmd := exec.Command(system32("shutdown.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		return errors.New("Windows refused the shutdown request.")
	}
	return nil
}

func power(name string) error {
	switch name {
	case "lock":
		if ok, _, _ := pLockWorkStation.Call(); ok == 0 {
			return errors.New("Windows couldn't lock the PC.")
		}
	case "sleep":
		enableShutdownPrivilege()
		go pSetSuspendState.Call(0, 0, 0) // returns only after the PC wakes
	case "screen-off":
		pPostMessage.Call(0xFFFF, 0x0112, 0xF170, 2) // broadcast SC_MONITORPOWER, off
	case "restart":
		return shutdownCmd("/r", "/t", "8")
	case "shutdown":
		return shutdownCmd("/s", "/t", "8")
	case "cancel-shutdown":
		return shutdownCmd("/a")
	}
	return nil
}

func enableShutdownPrivilege() {
	var t windows.Token
	if windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &t) != nil {
		return
	}
	defer t.Close()
	p := windows.Tokenprivileges{PrivilegeCount: 1}
	if windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr("SeShutdownPrivilege"), &p.Privileges[0].Luid) != nil {
		return
	}
	p.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	windows.AdjustTokenPrivileges(t, false, &p, 0, nil, nil)
}

func firewallCommand(exe string, port int) string {
	netsh := system32("netsh.exe") + " advfirewall firewall "
	// Dismissing the Windows prompt leaves a block rule, which beats any allow
	// rule, so rules for this program are cleared first.
	return fmt.Sprintf(`/c "%sdelete rule name=all program="%s" & %sadd rule name="%s" dir=in action=allow program="%s" protocol=TCP localport=%d remoteip=localsubnet"`,
		netsh, exe, netsh, appName, exe, port)
}

func allowFirewall(port int) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	err = windows.ShellExecute(0, windows.StringToUTF16Ptr("runas"), windows.StringToUTF16Ptr(system32("cmd.exe")),
		windows.StringToUTF16Ptr(firewallCommand(exe, port)), nil, windows.SW_HIDE)
	if err != nil {
		return errors.New("Windows didn't allow the change.")
	}
	return nil
}

// ---- Start with Windows ----

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func autostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(appName)
	return err == nil
}

func setAutostart(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(appName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(appName, `"`+exe+`" -background`)
}

// refreshAutostart keeps the entry right after the .exe has been moved.
func refreshAutostart() {
	if autostartEnabled() {
		setAutostart(true)
	}
}

func showError(msg string) {
	windows.MessageBox(0, windows.StringToUTF16Ptr(msg), windows.StringToUTF16Ptr(appName), windows.MB_ICONERROR)
}
