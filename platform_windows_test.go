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

func TestSoundOutputsRead(t *testing.T) {
	list, err := soundOutputs()
	if err != nil {
		t.Skip("no sound service here:", err)
	}
	on := 0
	for _, o := range list {
		if o.ID == "" || o.Name == "" || o.Name == "Unnamed output" {
			t.Errorf("%+v", o)
		}
		if o.On {
			on++
		}
		t.Log(o.On, o.Name)
	}
	if len(list) > 0 && on != 1 {
		t.Errorf("%d of %d are on", on, len(list))
	}
}
