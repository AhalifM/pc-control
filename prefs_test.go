package main

import (
	"testing"
)

func TestPrefsAreSharedAndKept(t *testing.T) {
	s, _, ts := start(t)
	a := dial(t, ts, s.cfg.token())
	if got := next(t, a, "hello")["prefs"]; got != nil {
		t.Fatalf("prefs before any were set: %v", got)
	}
	say(a, `["a","prefs-set","{\"stripLeft\":true,\"aim\":0.7,\"speed\":99,\"tap\":false}"]`, `["a","prefs-set","nope"]`)
	next(t, a, "note") // the bad one is refused, after the good one was saved

	b := dial(t, ts, s.cfg.token())
	got := next(t, b, "hello")["prefs"].(map[string]any)
	if got["stripLeft"] != true || got["aim"] != 0.7 || got["speed"] != 2.5 || got["tap"] != false || got["natural"] != true {
		t.Fatalf("%v", got)
	}
	again, err := loadConfig(s.cfg.path)
	if err != nil || again.prefs() == nil || !again.prefs().StripLeft {
		t.Fatalf("not kept: %+v %v", again.prefs(), err)
	}
}
