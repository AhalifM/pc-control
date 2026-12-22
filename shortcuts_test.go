package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

// next reads until a message of the given type arrives.
func next(t *testing.T, c *websocket.Conn, kind string) map[string]any {
	t.Helper()
	for range 10 {
		var m map[string]any
		if err := c.ReadJSON(&m); err != nil {
			t.Fatal(err)
		}
		if m["type"] == kind {
			return m
		}
	}
	t.Fatalf("no %q message", kind)
	return nil
}

func TestShortcutsSaveAndOpen(t *testing.T) {
	s, _, ts := start(t)
	s.findApps = func() ([]app, error) { return []app{{"Claude!App", "Claude"}}, nil }
	opened := make(chan string, 1)
	s.openApp = func(id string) error { opened <- id; return nil }
	c := dial(t, ts, s.cfg.token())
	if got := next(t, c, "hello")["shortcuts"].([]any); len(got) != shortcutSlots {
		t.Fatalf("hello has %d shortcuts", len(got))
	}
	say(c, `["a","apps"]`)
	if got := fmt.Sprint(next(t, c, "apps")["list"]); !strings.Contains(got, "Claude") {
		t.Fatal(got)
	}
	say(c, `["a","shortcut-set","{\"slot\":1,\"kind\":\"app\",\"label\":\"Claude\",\"value\":\"Claude!App\"}"]`)
	next(t, c, "shortcuts")
	say(c, `["a","shortcut-open","1"]`)
	if id := <-opened; id != "Claude!App" {
		t.Fatalf("opened %q", id)
	}
	again, err := loadConfig(s.cfg.path)
	if err != nil || again.shortcuts()[1] != (shortcut{"app", "Claude", "Claude!App"}) {
		t.Fatalf("not kept: %+v %v", again.shortcuts(), err)
	}
	s.openApp = func(string) error { return errors.New("gone") }
	say(c, `["a","shortcut-open","1"]`)
	if got := next(t, c, "note")["text"].(string); !strings.Contains(got, "Claude") {
		t.Fatal(got)
	}
}

func TestShortcutsRefuseAnythingElse(t *testing.T) {
	s, _, _ := start(t)
	s.openApp = func(id string) error { t.Errorf("opened %q", id); return nil }
	for _, bad := range []string{
		``, `{"slot":4,"kind":"text","label":"a","value":"b"}`, `{"slot":-1,"kind":"text","label":"a","value":"b"}`,
		`{"slot":0,"kind":"app","label":"Calc","value":"C:\\Windows\\System32\\calc.exe"}`, // never listed
		`{"slot":0,"kind":"run","label":"a","value":"b"}`, `{"slot":0,"kind":"text","label":" ","value":"b"}`,
		`{"slot":0,"kind":"text","label":"a","value":"` + strings.Repeat("x", maxSnippet+1) + `"}`,
	} {
		if s.setShortcut(bad) == nil {
			t.Errorf("accepted %.80s", bad)
		}
	}
	if err := s.setShortcut(`{"slot":0,"kind":"text","label":"Mail","value":"me@example.com"}`); err != nil {
		t.Fatal(err)
	}
	for _, slot := range []string{"0", "1", "9", "-1", "x", ""} { // text, empty, and nonsense
		if s.openShortcut(slot) == nil {
			t.Errorf("slot %q opened", slot)
		}
	}
	if err := s.setShortcut(`{"slot":0,"kind":""}`); err != nil || s.cfg.shortcuts()[0] != (shortcut{}) {
		t.Fatalf("not removed: %v", err)
	}
}
