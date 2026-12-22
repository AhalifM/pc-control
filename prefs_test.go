package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrefsAreSharedAndKept(t *testing.T) {
	s, _, ts := start(t)
	a := dial(t, ts, s.cfg.token())
	if got := next(t, a, "hello")["prefs"]; got != nil {
		t.Fatalf("prefs before any were set: %v", got)
	}
	say(a, `["a","prefs-set","{\"strip\":\"middle\",\"aim\":0.7,\"speed\":99,\"tap\":false}"]`, `["a","prefs-set","nope"]`)
	if m := next(t, a, "prefs"); m["ok"] != true {
		t.Fatalf("the good one: %v", m)
	}
	if m := next(t, a, "prefs"); m["ok"] != false || m["text"] == "" {
		t.Fatalf("the bad one: %v", m)
	}

	b := dial(t, ts, s.cfg.token())
	got := next(t, b, "hello")["prefs"].(map[string]any)
	if got["strip"] != "middle" || got["aim"] != 0.7 || got["speed"] != 2.5 || got["tap"] != false || got["natural"] != true || got["ticks"] != true {
		t.Fatalf("%v", got)
	}
	again, err := loadConfig(s.cfg.path)
	if err != nil || again.prefs() == nil || again.prefs().Strip != "middle" {
		t.Fatalf("not kept: %+v %v", again.prefs(), err)
	}
}

func TestScrollTicksCanBeTurnedOff(t *testing.T) {
	s, _, _ := start(t)
	if err := s.cfg.setPrefs(`{"ticks":false}`); err != nil {
		t.Fatal(err)
	}
	if again, err := loadConfig(s.cfg.path); err != nil || *again.prefs().Ticks {
		t.Fatal("still on", err)
	}
}

func TestOldStripChoiceIsKept(t *testing.T) {
	for old, want := range map[string]string{`"stripLeft":true`: "left", `"stripLeft":false`: "right", `"strip":"sideways"`: "right", `"strip":"middle","stripLeft":true`: "middle"} {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(`{"prefs":{"speed":1,"aim":1,"steady":1,"scroll":1,`+old+`}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := loadConfig(p)
		if err != nil || c.prefs() == nil || c.prefs().Strip != want || !*c.prefs().Ticks {
			t.Errorf("%s: %+v %v, want %s", old, c.prefs(), err, want)
		}
	}
}
