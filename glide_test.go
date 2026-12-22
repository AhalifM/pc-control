package main

import (
	"fmt"
	"testing"
	"time"
)

func (f *fakeInput) glides(t *testing.T) (n, x, y, biggest int, last string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, l := range f.log {
		var dx, dy int
		if c, _ := fmt.Sscanf(l, "glide %d %d", &dx, &dy); c == 2 {
			n, x, y, biggest = n+1, x+dx, y+dy, max(biggest, dx, -dx)
		}
		last = l
	}
	return
}

func TestGlideSpreadsWithoutLosingPixels(t *testing.T) {
	s, in, ts := start(t)
	s.glide.spread = glideSpread
	c := dial(t, ts, s.cfg.token())
	for range 10 {
		say(c, `["g",31,-7]`)
		time.Sleep(16 * time.Millisecond)
	}
	time.Sleep(3 * glideSpread)
	n, x, y, biggest, _ := in.glides(t)
	if x != 310 || y != -70 {
		t.Fatalf("moved %d,%d, want 310,-70", x, y)
	}
	if n <= 10 || biggest >= 31 {
		t.Fatalf("not spread out: %d moves, biggest %d", n, biggest)
	}
}

func TestClickLandsWhereAimed(t *testing.T) {
	s, in, ts := start(t)
	s.glide.spread = time.Second
	c := dial(t, ts, s.cfg.token())
	say(c, `["g",50,20]`, `["d","left",[]]`)
	for range 100 {
		if _, x, y, _, last := in.glides(t); last == "left true" {
			if x != 50 || y != 20 {
				t.Fatalf("clicked at %d,%d, want 50,20", x, y)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no click")
}
