//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
)

// PhonePad controls Windows PCs. On other systems it only prints what it would
// have done, which is enough to work on the phone page and run the tests.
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
func installedApps() ([]app, error)         { return []app{{"demo", "Demo app"}}, nil }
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
