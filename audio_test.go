package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestSoundOutputs(t *testing.T) {
	s, _, ts := start(t)
	now := "a"
	s.outputs = func() ([]output, error) {
		return []output{{"a", "Speakers", now == "a"}, {"b", "Monitor", now == "b"}}, nil
	}
	s.useOutput = func(id string) error { now = id; return nil }
	c := dial(t, ts, s.cfg.token())
	say(c, `["a","audio-get"]`)
	if got := next(t, c, "audio"); got["changed"] != false || !strings.Contains(fmt.Sprint(got["list"]), "id:a name:Speakers on:true") {
		t.Fatal(got)
	}
	say(c, `["a","audio-set","b"]`)
	if got := next(t, c, "audio"); got["changed"] != true || !strings.Contains(fmt.Sprint(got["list"]), "id:b name:Monitor on:true") {
		t.Fatal(got)
	}

	s.useOutput = func(id string) error { t.Errorf("switched to %q", id); return nil }
	say(c, `["a","audio-set","unplugged"]`)
	if got := next(t, c, "audio"); got["changed"] != false {
		t.Fatal(got)
	}
	next(t, c, "note")

	s.useOutput = func(string) error { return errors.New("no") }
	say(c, `["a","audio-set","a"]`)
	next(t, c, "note")
	s.outputs = func() ([]output, error) { return nil, errors.New("no") }
	say(c, `["a","audio-get"]`)
	next(t, c, "note")
}
