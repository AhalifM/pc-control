//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// PhonePad controls Windows PCs. On other systems it only prints what it would
// have done and shows made-up windows and apps, which is enough to work on the phone page and run the tests.
type logInjector struct{}

func newInjector() injector { return logInjector{} }

func (logInjector) Move(dx, dy int) error         { fmt.Println("move", dx, dy); return nil }
func (logInjector) Glide(dx, dy int) error        { fmt.Println("glide", dx, dy); return nil }
func (logInjector) Width() int                    { return 1920 }
func (logInjector) Wheel(dx, dy int) error        { fmt.Println("wheel", dx, dy); return nil }
func (logInjector) Button(b string, d bool) error { fmt.Println("button", b, d); return nil }
func (logInjector) Key(k string, d bool) error    { fmt.Println("key", k, d); return nil }
func (logInjector) Text(s string) error           { fmt.Printf("text %q\n", s); return nil }

var errWindowsOnly = errors.New("This only works on Windows.")

func clipboardGet() (string, error)         { return "", errWindowsOnly }
func clipboardSet(string) error             { return errWindowsOnly }
func openURL(string) error                  { return nil }
func openApp(id string) error               { fmt.Println("open", id); return nil }
func soundOutputs() ([]output, error)       { return []output{{"demo", "Demo speakers", true}}, nil }
func useSoundOutput(id string) error        { fmt.Println("output", id); return nil }
func power(string) error                    { return errWindowsOnly }
func allowFirewall(int) error               { return errWindowsOnly }
func autostartEnabled() bool                { return false }
func setAutostart(bool) error               { return errWindowsOnly }
func refreshAutostart()                     {}
func showError(msg string)                  { fmt.Fprintln(os.Stderr, msg) }
func runUI(_ *server, e <-chan error) error { return <-e }

func hidden(c *exec.Cmd) *exec.Cmd { return c }

func listWindows() []openWindow {
	return []openWindow{
		{ID: "1", Title: "Weekend plans - Google Docs", App: "Google Chrome", Active: true},
		{ID: "2", Title: "Discover Weekly", App: "Spotify"},
		{ID: "3", Title: "Photos from Lisbon", App: "File Explorer"},
		{ID: "4", Title: "budget-2027.xlsx - Excel", App: "Microsoft Excel"},
		{ID: "5", Title: "server.go - pc-control", App: "Visual Studio Code"},
	}
}
func focusWindow(id string) error { fmt.Println("focus", id); return nil }
func closeWindow(id string) error { fmt.Println("close", id); return nil }
func listApps() []installedApp {
	var out []installedApp
	for _, n := range []string{"Calculator", "File Explorer", "Google Chrome", "Microsoft Excel", "Notepad", "Paint", "Photos", "Settings", "Spotify", "Steam", "VLC media player"} {
		out = append(out, installedApp{ID: "app:" + n, Name: n})
	}
	return out
}
func launchApp(id string) error { fmt.Println("launch", id); return nil }
func loadIcon(string) []byte    { return nil }

func runMediaHelper() {
	s := mediaState{Volume: 42, Title: "Midnight City", Artist: "M83", Playing: true}
	mediaHelper(os.Stdin, os.Stdout, func() mediaState { return s }, func(c mediaCommand) {
		if c.Volume != nil {
			s.Volume = *c.Volume
		}
		if c.Mute != nil {
			s.Muted = *c.Mute
		}
	})
}
