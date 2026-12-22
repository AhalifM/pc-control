package main

import "testing"

func TestAbsoluteLandsOnTheSamePixel(t *testing.T) {
	for _, s := range []struct{ origin, size int }{{0, 1920}, {0, 1080}, {-1920, 4480}, {-300, 1366}, {0, 7680}} {
		for v := s.origin; v < s.origin+s.size; v++ {
			if got := s.origin + int(absolute(v, s.origin, s.size))*s.size/65536; got != v {
				t.Fatalf("%+v: %d became %d", s, v, got)
			}
		}
		if absolute(s.origin-50, s.origin, s.size) != 0 || absolute(s.origin+s.size+50, s.origin, s.size) > 65535 {
			t.Fatalf("%+v: not clamped", s)
		}
	}
}
