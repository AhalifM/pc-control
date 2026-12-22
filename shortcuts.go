package main

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The row of buttons people set up themselves. They are kept on the PC, so
// every paired phone has them and adding the page again doesn't lose them.

const (
	shortcutSlots = 4
	maxLabel      = 24
	maxSnippet    = 2000
)

type shortcut struct {
	Kind  string `json:"kind"` // app, text or keys; empty when not set up
	Label string `json:"label"`
	Value string `json:"value"` // app ID, the text, or a combo like ctrl+c
}

func (c *config) shortcuts() [shortcutSlots]shortcut {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Shortcuts
}

// tidyShortcuts updates apps saved before the app list used full shell names.
func (c *config) tidyShortcuts() {
	for i := range c.Shortcuts {
		if sc := &c.Shortcuts[i]; sc.Kind == "app" && !strings.HasPrefix(sc.Value, appsFolder) && !strings.HasSuffix(strings.ToLower(sc.Value), ".lnk") {
			sc.Value = appsFolder + sc.Value
		}
	}
}

// setShortcut only accepts apps the PC has listed: a phone can't make it run
// anything else this way.
func (s *server) setShortcut(arg string) error {
	var in struct {
		Slot int `json:"slot"`
		shortcut
	}
	if json.Unmarshal([]byte(arg), &in) != nil || in.Slot < 0 || in.Slot >= shortcutSlots {
		return errors.New("That shortcut couldn't be saved.")
	}
	n := in.shortcut
	n.Label = strings.TrimSpace(n.Label)
	switch n.Kind {
	case "":
		n = shortcut{}
	case "app":
		known := s.pc.known(n.Value)
		// Renaming a saved app must work before the list has been asked for.
		if old := s.cfg.shortcuts()[in.Slot]; !known && (old.Kind != "app" || old.Value != n.Value) {
			return errors.New("That app isn't installed on the PC.")
		}
	case "text", "keys":
	default:
		return errors.New("That shortcut couldn't be saved.")
	}
	if n.Kind != "" && (n.Label == "" || n.Value == "") {
		return errors.New("A shortcut needs a name and something to do.")
	}
	if utf8.RuneCountInString(n.Label) > maxLabel || utf8.RuneCountInString(n.Value) > maxSnippet {
		return errors.New("That shortcut is too long.")
	}
	s.cfg.mu.Lock()
	s.cfg.Shortcuts[in.Slot] = n
	s.cfg.mu.Unlock()
	return s.cfg.save()
}

// openShortcut opens the app saved in a slot. Text and keys are sent by the
// phone, like any other typing.
func (s *server) openShortcut(slot string) error {
	i, err := strconv.Atoi(slot)
	if err != nil || i < 0 || i >= shortcutSlots {
		return errors.New("That shortcut isn't set up.")
	}
	sc := s.cfg.shortcuts()[i]
	if sc.Kind != "app" {
		return errors.New("That shortcut isn't set up.")
	}
	if s.openApp(sc.Value) != nil {
		return errors.New("Couldn't open " + sc.Label + ". It may have been uninstalled.")
	}
	return nil
}
