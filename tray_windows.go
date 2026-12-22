package main

import (
	_ "embed"
	"time"

	"fyne.io/systray"
)

//go:embed winres/icon.ico
var iconICO []byte

func runUI(s *server, errc <-chan error) error {
	var failed error
	systray.Run(func() {
		systray.SetIcon(iconICO)
		systray.SetTooltip(appName)
		show := systray.AddMenuItem("Pair a phone", "Show the QR code")
		auto := systray.AddMenuItemCheckbox("Start with Windows", "", autostartEnabled())
		systray.AddSeparator()
		quit := systray.AddMenuItem("Quit PhonePad", "")
		systray.SetOnTapped(func() { openURL(dashboardURL(s.cfg.Port)) })
		go func() {
			// The pairing page has the same switch, so keep the tick in step.
			tick := time.NewTicker(3 * time.Second)
			for {
				select {
				case <-show.ClickedCh:
					openURL(dashboardURL(s.cfg.Port))
				case <-auto.ClickedCh:
					setAutostart(!autostartEnabled())
				case <-tick.C:
				case <-quit.ClickedCh:
					systray.Quit()
					return
				case failed = <-errc:
					systray.Quit()
					return
				}
				if autostartEnabled() {
					auto.Check()
				} else {
					auto.Uncheck()
				}
			}
		}()
	}, func() {})
	return failed
}
