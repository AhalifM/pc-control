package main

import (
	"math"
	"sync"
	"time"
)

// Aiming updates arrive about 60 times a second, unevenly over Wi-Fi. Spreading
// each one over a little more than two updates turns the jumps into steady
// motion, for about 20 ms of delay.
const (
	glideSpread = 40 * time.Millisecond
	glideTick   = 4 * time.Millisecond
)

type pulse struct {
	x, y int
	at   time.Time
}

// glider is guarded by the server's inputMu; its callers hold it.
type glider struct {
	inj    injector
	mu     *sync.Mutex
	spread time.Duration

	pulses       []pulse
	doneX, doneY int // from pulses that are finished
	sentX, sentY int // what the cursor has actually moved
	running      bool
	err          error
}

// add queues a move. It returns the last error from moving, which happens later.
func (g *glider) add(x, y int) error {
	g.pulses = append(g.pulses, pulse{x, y, time.Now()})
	if g.spread <= 0 {
		g.flush()
	} else if !g.running {
		g.running = true
		go g.run()
	}
	err := g.err
	g.err = nil
	return err
}

func (g *glider) run() {
	tick := time.NewTicker(glideTick)
	defer tick.Stop()
	for range tick.C {
		g.mu.Lock()
		g.step(time.Now())
		if len(g.pulses) == 0 {
			g.running = false
			g.mu.Unlock()
			return
		}
		g.mu.Unlock()
	}
}

// flush finishes at once, so a click lands where the phone was aiming.
func (g *glider) flush() { g.step(time.Now().Add(g.spread + time.Hour)) }

func (g *glider) step(now time.Time) {
	var x, y float64
	left := g.pulses[:0]
	for _, p := range g.pulses {
		part := float64(now.Sub(p.at)) / float64(max(g.spread, 1))
		if part >= 1 {
			g.doneX += p.x
			g.doneY += p.y
			continue
		}
		left = append(left, p)
		x += part * float64(p.x)
		y += part * float64(p.y)
	}
	g.pulses = left
	dx := g.doneX + int(math.Round(x)) - g.sentX
	dy := g.doneY + int(math.Round(y)) - g.sentY
	g.sentX += dx
	g.sentY += dy
	if dx != 0 || dy != 0 {
		if err := g.inj.Glide(dx, dy); err != nil {
			g.err = err
		}
	}
	if len(left) == 0 {
		g.doneX, g.doneY, g.sentX, g.sentY = 0, 0, 0, 0
	}
}
