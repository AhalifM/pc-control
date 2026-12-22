package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dwmapi  = windows.NewLazySystemDLL("dwmapi.dll")
	gdi32   = windows.NewLazySystemDLL("gdi32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	pGetWindowText      = user32.NewProc("GetWindowTextW")
	pGetWindow          = user32.NewProc("GetWindow")
	pGetWindowLong      = user32.NewProc("GetWindowLongPtrW")
	pIsIconic           = user32.NewProc("IsIconic")
	pShowWindowAsync    = user32.NewProc("ShowWindowAsync")
	pSetForeground      = user32.NewProc("SetForegroundWindow")
	pPrivateExtractIcon = user32.NewProc("PrivateExtractIconsW")
	pDrawIconEx         = user32.NewProc("DrawIconEx")
	pDestroyIcon        = user32.NewProc("DestroyIcon")
	pDwmGetAttribute    = dwmapi.NewProc("DwmGetWindowAttribute")
	pCreateDC           = gdi32.NewProc("CreateCompatibleDC")
	pDeleteDC           = gdi32.NewProc("DeleteDC")
	pCreateDIB          = gdi32.NewProc("CreateDIBSection")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pGetDIBits          = gdi32.NewProc("GetDIBits")
	pItemFromName       = shell32.NewProc("SHCreateItemFromParsingName")

	iidImageFactory = guid("bcc18b79-ba16-442f-80c4-8a59c30c463b")
)

// ---- Open windows ----

var enum struct {
	sync.Mutex
	found    []windows.HWND
	callback uintptr
}

func init() {
	// Go can only ever make a limited number of callbacks, so share one.
	enum.callback = syscall.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		enum.found = append(enum.found, h)
		return 1
	})
}

func topWindows() []windows.HWND {
	enum.Lock()
	defer enum.Unlock()
	enum.found = nil
	windows.EnumWindows(enum.callback, nil)
	return enum.found
}

// onTaskbar follows the rules Windows uses to decide what Alt+Tab shows.
func onTaskbar(h windows.HWND) bool {
	if !windows.IsWindowVisible(h) {
		return false
	}
	const exStyle = ^uintptr(19) // GWL_EXSTYLE, -20
	style, _, _ := pGetWindowLong.Call(uintptr(h), exStyle)
	owner, _, _ := pGetWindow.Call(uintptr(h), 4)
	if style&0x80 != 0 || (owner != 0 && style&0x40000 == 0) || style&0x08000000 != 0 {
		return false // tool window, owned dialog, or never activated
	}
	var cloaked uint32 // suspended Store apps and windows on other desktops
	pDwmGetAttribute.Call(uintptr(h), 14, uintptr(unsafe.Pointer(&cloaked)), 4)
	return cloaked == 0
}

func windowTitle(h windows.HWND) string {
	buf := make([]uint16, 512)
	n, _, _ := pGetWindowText.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return strings.TrimSpace(windows.UTF16ToString(buf[:n]))
}

func windowExe(h windows.HWND) string {
	var pid uint32
	windows.GetWindowThreadProcessId(h, &pid)
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(p)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(p, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

var appNames sync.Map // exe path -> display name

// appName prefers the name in the .exe's details ("Google Chrome").
func appNameOf(exe string) string {
	if exe == "" {
		return ""
	}
	if n, ok := appNames.Load(exe); ok {
		return n.(string)
	}
	name := fileDescription(exe)
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
	}
	appNames.Store(exe, name)
	return name
}

func fileDescription(exe string) string {
	size, err := windows.GetFileVersionInfoSize(exe, nil)
	if err != nil || size == 0 {
		return ""
	}
	info := make([]byte, size)
	if windows.GetFileVersionInfo(exe, 0, size, unsafe.Pointer(&info[0])) != nil {
		return ""
	}
	var lang *[2]uint16
	var n uint32
	if windows.VerQueryValue(unsafe.Pointer(&info[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&lang), &n) != nil || n < 4 {
		return ""
	}
	var text *uint16
	key := `\StringFileInfo\` + hex4(lang[0]) + hex4(lang[1]) + `\FileDescription`
	if windows.VerQueryValue(unsafe.Pointer(&info[0]), key, unsafe.Pointer(&text), &n) != nil || n == 0 {
		return ""
	}
	return strings.TrimSpace(windows.UTF16PtrToString(text))
}

func hex4(v uint16) string {
	s := strconv.FormatUint(uint64(v), 16)
	return strings.Repeat("0", 4-len(s)) + s
}

func listWindows() []openWindow {
	front := windows.GetForegroundWindow()
	out := []openWindow{}
	for _, h := range topWindows() {
		if !onTaskbar(h) {
			continue
		}
		title := windowTitle(h)
		if title == "" || title == "Program Manager" {
			continue
		}
		exe := windowExe(h)
		low := strings.ToLower(exe)
		out = append(out, openWindow{
			ID: strconv.FormatUint(uint64(h), 10), Title: title, App: appNameOf(exe), Active: h == front, iconSource: exe,
			store: strings.HasSuffix(low, `\applicationframehost.exe`) || strings.Contains(low, `\windowsapps\`) || strings.Contains(low, `\systemapps\`),
		})
	}
	return out
}

// takeForeground makes Windows treat PhonePad as the program the person last
// used. Without it, Windows only flashes the taskbar button. The event itself
// does nothing.
func takeForeground() { sendMouse(mouseInput{}) }

func hwnd(id string) windows.HWND {
	n, _ := strconv.ParseUint(id, 10, 64)
	return windows.HWND(n)
}

func focusWindow(id string) error {
	h := hwnd(id)
	if !windowOpen(id) {
		return errors.New("That window is already closed.")
	}
	if min, _, _ := pIsIconic.Call(uintptr(h)); min != 0 {
		pShowWindowAsync.Call(uintptr(h), windows.SW_RESTORE)
	}
	for range 5 {
		takeForeground()
		pSetForeground.Call(uintptr(h))
		time.Sleep(30 * time.Millisecond)
		if windows.GetForegroundWindow() == h {
			return nil
		}
	}
	return errors.New("Windows didn't bring that window to the front.")
}

func closeWindow(id string) error {
	if !windowOpen(id) {
		return nil
	}
	if ok, _, _ := pPostMessage.Call(uintptr(hwnd(id)), 0x0010, 0, 0); ok == 0 { // WM_CLOSE: the app can still ask to save
		return errors.New("Windows didn't let PhonePad close that window.")
	}
	return nil
}

// ---- Installed apps ----

func listApps() []installedApp {
	apps := startApps()
	if len(apps) == 0 {
		apps = startMenuShortcuts()
	}
	sort.SliceStable(apps, func(a, b int) bool { return strings.ToLower(apps[a].Name) < strings.ToLower(apps[b].Name) })
	return apps
}

// startApps asks Windows for everything in the Start menu, Store apps included.
func startApps() []installedApp {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := hidden(exec.CommandContext(ctx, system32(`WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command",
		"[Console]::OutputEncoding=[Text.Encoding]::UTF8; ConvertTo-Json -Compress @(Get-StartApps | Select-Object Name,AppID)"))
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parseStartApps(out)
}

func startMenuShortcuts() []installedApp {
	seen := map[string]bool{}
	var out []installedApp
	for _, base := range []string{os.Getenv("APPDATA"), os.Getenv("ProgramData")} {
		if base == "" {
			continue
		}
		filepath.WalkDir(filepath.Join(base, `Microsoft\Windows\Start Menu\Programs`), func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.EqualFold(filepath.Ext(p), ".lnk") {
				return nil
			}
			name := strings.TrimSuffix(e.Name(), filepath.Ext(p))
			if !seen[strings.ToLower(name)] && !boring(name) {
				seen[strings.ToLower(name)] = true
				out = append(out, installedApp{ID: p, Name: name})
			}
			return nil
		})
	}
	return out
}

func launchApp(id string) error {
	takeForeground()
	if openURL(id) != nil {
		return errors.New("Windows couldn't start that app.")
	}
	return nil
}

// ---- Icons ----

const iconSize = 64

func loadIcon(source string) []byte {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var img *image.RGBA
	if strings.EqualFold(filepath.Ext(source), ".exe") && !strings.HasPrefix(source, "shell:") {
		img = exeIcon(source)
	}
	if img == nil {
		img = shellIcon(source)
	}
	if img == nil {
		return nil
	}
	var b bytes.Buffer
	if png.Encode(&b, img) != nil {
		return nil
	}
	return b.Bytes()
}

type bitmapHeader struct {
	size          uint32
	width, height int32
	planes, bits  uint16
	compression   uint32
	_             [5]uint32
	_             [4]uint32 // room for a colour table
}

// fromBGRA converts Windows' pixel order. Both use premultiplied alpha.
func fromBGRA(px []byte) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, iconSize, iconSize))
	opaque := true // old icons leave the alpha channel empty
	for i := 3; i < len(px); i += 4 {
		opaque = opaque && px[i] == 0
	}
	any := false
	for i := 0; i < len(px); i += 4 {
		b, g, r, a := px[i], px[i+1], px[i+2], px[i+3]
		any = any || a|r|g|b != 0
		if opaque && r|g|b != 0 {
			a = 255
		}
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = r, g, b, a
	}
	if !any {
		return nil
	}
	return img
}

func exeIcon(path string) *image.RGBA {
	var icon uintptr
	var id uint32
	n, _, _ := pPrivateExtractIcon.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(path))), 0, iconSize, iconSize,
		uintptr(unsafe.Pointer(&icon)), uintptr(unsafe.Pointer(&id)), 1, 0)
	if n == 0 || n == 0xFFFFFFFF || icon == 0 {
		return nil
	}
	defer pDestroyIcon.Call(icon)
	dc, _, _ := pCreateDC.Call(0)
	defer pDeleteDC.Call(dc)
	h := bitmapHeader{size: 40, width: iconSize, height: -iconSize, planes: 1, bits: 32}
	var bits unsafe.Pointer
	bmp, _, _ := pCreateDIB.Call(dc, uintptr(unsafe.Pointer(&h)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 {
		return nil
	}
	defer pDeleteObject.Call(bmp)
	old, _, _ := pSelectObject.Call(dc, bmp)
	defer pSelectObject.Call(dc, old)
	if ok, _, _ := pDrawIconEx.Call(dc, 0, 0, icon, iconSize, iconSize, 0, 0, 3); ok == 0 {
		return nil
	}
	return fromBGRA(bytes.Clone(unsafe.Slice((*byte)(bits), iconSize*iconSize*4)))
}

// shellIcon draws any Start menu entry, including Store apps.
func shellIcon(name string) *image.RGBA {
	windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	defer windows.CoUninitialize()
	var item *comObject
	r, _, _ := pItemFromName.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(name))), 0,
		uintptr(unsafe.Pointer(iidImageFactory)), uintptr(unsafe.Pointer(&item)))
	if check(r) != nil || item == nil {
		return nil
	}
	defer item.release()
	var bmp uintptr
	const size = iconSize | iconSize<<32                                           // a SIZE struct, passed by value
	if item.call(3, size, 0x4, uintptr(unsafe.Pointer(&bmp))) != nil || bmp == 0 { // GetImage, icon only
		return nil
	}
	defer pDeleteObject.Call(bmp)
	dc, _, _ := pCreateDC.Call(0)
	defer pDeleteDC.Call(dc)
	h := bitmapHeader{size: 40, width: iconSize, height: -iconSize, planes: 1, bits: 32}
	px := make([]byte, iconSize*iconSize*4)
	n, _, _ := pGetDIBits.Call(dc, bmp, 0, iconSize, uintptr(unsafe.Pointer(&px[0])), uintptr(unsafe.Pointer(&h)), 0)
	if n == 0 {
		return nil
	}
	return fromBGRA(px)
}
