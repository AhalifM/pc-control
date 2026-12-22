package main

import (
	"encoding/json"
	"errors"
)

// prefs are the phone page's settings. Browsers keep storage apart for the
// plain page, the secure page and the home screen, so the PC holds the copy
// that they all share.
type prefs struct {
	Speed   float64 `json:"speed"`
	Aim     float64 `json:"aim"`
	Steady  float64 `json:"steady"`
	Scroll  float64 `json:"scroll"`
	Natural bool    `json:"natural"`
	Strip   string  `json:"strip"` // left, middle or right
	Tap     bool    `json:"tap"`
	Buzz    bool    `json:"buzz"`
	Ticks   *bool   `json:"ticks"` // vibrate while scrolling; on unless turned off

	StripLeft bool `json:"stripLeft,omitempty"` // from before there was a middle
}

func (p *prefs) tidy() {
	for _, v := range []*float64{&p.Speed, &p.Aim, &p.Steady, &p.Scroll} {
		*v = max(0.4, min(2.5, *v)) // the range of the sliders
	}
	if p.Strip != "left" && p.Strip != "middle" && p.Strip != "right" {
		p.Strip = "right"
		if p.StripLeft {
			p.Strip = "left"
		}
	}
	p.StripLeft = false
	if p.Ticks == nil {
		on := true
		p.Ticks = &on
	}
}

// prefs is nil until a phone has changed a setting.
func (c *config) prefs() *prefs {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Prefs
}

func (c *config) setPrefs(arg string) error {
	p := &prefs{Speed: 1, Aim: 1, Steady: 1, Scroll: 1, Natural: true, Tap: true, Buzz: true}
	if json.Unmarshal([]byte(arg), p) != nil {
		return errors.New("Those settings couldn't be saved.")
	}
	p.tidy()
	c.mu.Lock()
	c.Prefs = p
	c.mu.Unlock()
	return c.save()
}
