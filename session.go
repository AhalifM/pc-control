package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// injector is the part that differs per operating system.
type injector interface {
	Move(dx, dy int) error  // like a mouse, with the PC's own acceleration
	Glide(dx, dy int) error // exact pixels, so aiming back returns to the same spot
	Width() int             // of the main screen, in the same pixels
	Wheel(dx, dy int) error // 120 is one notch; positive is right / up
	Button(name string, down bool) error
	Key(name string, down bool) error
	Text(s string) error
}

var errUnknownKey = errors.New("unknown key")

const maxText = 20000

// greeting is the first thing a phone sends.
type greeting struct {
	Key string `json:"k"`
	PC  string `json:"pc"`  // another PC to control through this one
	Via bool   `json:"via"` // it is a PC passing on what its phone does
}

// session is one connected phone.
type session struct {
	srv  *server
	conn *websocket.Conn // nil for a link

	writeMu sync.Mutex
	warned  time.Time
	outbox  []any // a link's replies, waiting for its next response

	pc     string // the other PC this phone controls, if any
	via    bool
	remote *websocket.Conn // to that PC
	first  []byte          // what it said on connecting

	link   string     // a link's own id
	linkMu sync.Mutex // one batch at a time
	ended  bool
	idle   *time.Timer

	// What this phone is holding down, so a dropped connection can let go.
	keys    map[string]bool
	buttons map[string][]string // button -> modifiers pressed with it

	iconMu    sync.Mutex
	iconsSent map[string]bool
	busy      [4]atomic.Bool // a windows, apps, find or add request is still running
}

func (c *session) send(v any) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.conn == nil {
		c.outbox = append(c.outbox, v)
		return
	}
	c.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	c.conn.WriteJSON(v)
}

func (c *session) takeOutbox() []any {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	out := c.outbox
	c.outbox = nil
	if out == nil {
		out = []any{}
	}
	return out
}

func (c *session) hello() {
	if !c.via {
		c.sendPeers("")
	}
	if c.remote != nil {
		c.send(json.RawMessage(c.first))
		go c.relay()
		return
	}
	c.send(map[string]any{"type": "hello", "name": c.srv.name, "width": c.srv.inj.Width(),
		"shortcuts": c.srv.cfg.shortcuts(), "prefs": c.srv.cfg.prefs(),
		"alt": fmt.Sprintf("%s:%d", localName(), c.srv.cfg.Port)})
	c.send(map[string]any{"type": "favs", "list": c.srv.cfg.favourites()})
	c.send(mediaMessage(c.srv.med.current()))
	c.srv.med.ensure()
}

func (c *session) reject() { c.closeWith(closeBadKey, "pair again") }

func (c *session) closeWith(code int, reason string) {
	c.conn.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(code, reason), time.Now().Add(time.Second))
	c.conn.Close()
}

func (c *session) note(msg string) { c.send(map[string]string{"type": "note", "text": msg}) }

func (c *session) releaseAll() {
	if c.remote != nil {
		c.remote.Close() // that PC then lets go of what it holds
		return
	}
	c.srv.inputMu.Lock()
	defer c.srv.inputMu.Unlock()
	for b := range c.buttons {
		c.buttonUp(b)
	}
	for k := range c.keys {
		c.srv.inj.Key(k, false)
	}
}

// handle runs one message: a JSON array whose first item names the command.
func (c *session) handle(data []byte) {
	var m []json.RawMessage
	if json.Unmarshal(data, &m) != nil || len(m) == 0 {
		return
	}
	str := func(i int) (s string) {
		if i < len(m) {
			json.Unmarshal(m[i], &s)
		}
		return
	}
	num := func(i int) int {
		var f float64
		if i < len(m) {
			json.Unmarshal(m[i], &f)
		}
		return int(max(-20000, min(20000, f)))
	}
	mods := func(i int) (out []string) {
		var in []string
		if i < len(m) {
			json.Unmarshal(m[i], &in)
		}
		for _, k := range in {
			if k == "ctrl" || k == "shift" || k == "alt" || k == "win" {
				out = append(out, k)
			}
		}
		return
	}

	cmd := str(0)
	if strings.HasPrefix(cmd, "pc-") {
		if !c.via {
			c.peerCommand(cmd, str(1), str(2))
		}
		return
	}
	// The page's settings belong to the phone, not to the PC it is controlling.
	if c.remote != nil && !(cmd == "a" && str(1) == "prefs-set") {
		c.forward(data)
		return
	}
	switch cmd {
	case "p":
		c.send([]any{"p", num(1)})
		return
	case "a":
		c.action(str(1), str(2))
		return
	case "vol":
		v := num(1)
		c.srv.med.send(mediaCommand{Volume: &v})
		return
	case "mute":
		on := num(1) == 1
		c.srv.med.send(mediaCommand{Mute: &on})
		return
	case "favs":
		var list []favourite
		if len(m) > 1 && json.Unmarshal(m[1], &list) == nil {
			c.saveFavourites(list)
		}
		return
	case "wins":
		c.once(0, c.sendWindows)
		return
	case "apps":
		c.once(1, c.sendApps)
		return
	case "focus", "close", "launch":
		// Off the read loop: a slow app must not freeze the trackpad.
		id := str(1)
		go func() {
			if err := c.desktopAction(cmd, id); err != nil {
				c.note(err.Error())
			}
		}()
		return
	}

	c.srv.inputMu.Lock()
	inj := c.srv.inj
	var err error
	if cmd != "g" {
		c.srv.glide.flush()
	}
	switch cmd {
	case "m":
		err = inj.Move(num(1), num(2))
	case "g":
		err = c.srv.glide.add(num(1), num(2))
	case "s":
		err = inj.Wheel(num(1), num(2))
	case "z":
		err = c.with([]string{"ctrl"}, func() error { return inj.Wheel(0, num(1)) })
	case "d":
		err = c.buttonDown(str(1), mods(2))
	case "u":
		err = c.buttonUp(str(1))
	case "k":
		err = c.with(mods(2), func() error {
			if err := inj.Key(str(1), true); err != nil {
				return err
			}
			return inj.Key(str(1), false)
		})
	case "kd":
		if err = inj.Key(str(1), true); err == nil {
			c.keys[str(1)] = true
		}
	case "ku":
		delete(c.keys, str(1))
		err = inj.Key(str(1), false)
	case "b":
		for i := 0; i < min(num(1), 500) && err == nil; i++ {
			inj.Key("backspace", true)
			err = inj.Key("backspace", false)
		}
	case "t":
		if s := str(1); len(s) <= maxText*4 {
			err = inj.Text(s)
		}
	}
	c.srv.inputMu.Unlock()

	if err != nil && !errors.Is(err, errUnknownKey) && time.Since(c.warned) > 5*time.Second {
		c.warned = time.Now()
		c.note("Windows is blocking input. The PC may be locked or showing an admin prompt.")
	}
}

// with holds modifiers around fn, always letting go. A modifier the phone is
// already holding stays held.
func (c *session) with(mods []string, fn func() error) error {
	for _, k := range mods {
		if !c.keys[k] {
			c.srv.inj.Key(k, true)
		}
	}
	err := fn()
	for i := len(mods) - 1; i >= 0; i-- {
		if !c.keys[mods[i]] {
			c.srv.inj.Key(mods[i], false)
		}
	}
	return err
}

func (c *session) buttonDown(b string, mods []string) error {
	if _, held := c.buttons[b]; held {
		return nil
	}
	for _, k := range mods {
		c.srv.inj.Key(k, true)
	}
	c.buttons[b] = mods
	return c.srv.inj.Button(b, true)
}

func (c *session) buttonUp(b string) error {
	mods, held := c.buttons[b]
	if !held {
		return nil
	}
	delete(c.buttons, b)
	err := c.srv.inj.Button(b, false)
	for i := len(mods) - 1; i >= 0; i-- {
		c.srv.inj.Key(mods[i], false)
	}
	return err
}

func (c *session) action(name, arg string) {
	var err error
	switch name {
	case "clip-get":
		var text string
		if text, err = clipboardGet(); err == nil {
			c.send(map[string]string{"type": "clip", "text": text})
		}
	case "clip-set":
		if err = clipboardSet(arg); err == nil {
			c.note("Copied to the PC clipboard")
		}
	case "open":
		var u string
		if u, err = webURL(arg); err == nil {
			if err = openURL(u); err == nil {
				c.note("Opened on the PC")
			}
		}
	case "audio-get", "audio-set":
		go func() { // a Bluetooth speaker can be slow to answer
			var err error
			if name == "audio-get" {
				err = c.srv.sendOutputs(c, false)
			} else {
				err = c.srv.setOutput(c, arg)
			}
			if err != nil {
				c.note(err.Error())
			}
		}()
	case "prefs-set":
		// Always answered, so the page never says saved when it isn't.
		if err := c.srv.cfg.setPrefs(arg); err != nil {
			c.send(map[string]any{"type": "prefs", "ok": false, "text": "The PC couldn't save them."})
			return
		}
		c.send(map[string]any{"type": "prefs", "ok": true})
	case "shortcut-set":
		if err = c.srv.setShortcut(arg); err == nil {
			c.send(map[string]any{"type": "shortcuts", "list": c.srv.cfg.shortcuts()})
		}
	case "shortcut-open":
		go func() { // a slow app must not hold up the cursor either
			if err := c.srv.openShortcut(arg); err != nil {
				c.note(err.Error())
			}
		}()
	case "lock", "sleep", "screen-off", "restart", "shutdown", "cancel-shutdown":
		err = power(name)
	default:
		return
	}
	if err != nil {
		c.note(err.Error())
	}
}

// once runs fn in the background unless the same request is still running.
func (c *session) once(slot int, fn func()) {
	if c.busy[slot].CompareAndSwap(false, true) {
		go func() {
			defer c.busy[slot].Store(false)
			fn()
		}()
	}
}

func (c *session) sendWindows() {
	list := c.srv.pc.windows()
	c.send(map[string]any{"type": "windows", "list": list})
	var sources []string
	for _, w := range list {
		sources = append(sources, w.iconSource)
	}
	c.sendIcons(sources)
}

func (c *session) sendApps() {
	apps := c.srv.pc.installed()
	c.send(map[string]any{"type": "apps", "list": apps})
	// Favourites first: they are what is on screen.
	var sources []string
	for _, f := range c.srv.cfg.favourites() {
		sources = append(sources, f.App)
	}
	for _, a := range apps {
		sources = append(sources, a.ID)
	}
	c.sendIcons(sources)
}

// sendIcons sends each picture to a phone once, a few at a time.
func (c *session) sendIcons(sources []string) {
	c.iconMu.Lock()
	defer c.iconMu.Unlock()
	if c.iconsSent == nil {
		c.iconsSent = map[string]bool{}
	}
	batch := map[string]string{}
	flush := func() {
		if len(batch) > 0 {
			c.send(map[string]any{"type": "icons", "icons": batch})
			batch = map[string]string{}
		}
	}
	for _, src := range sources {
		if src == "" || c.iconsSent[src] {
			continue
		}
		c.iconsSent[src] = true
		if data := c.srv.pc.icon(src); data != "" {
			batch[iconKey(src)] = data
		}
		if len(batch) >= 12 {
			flush()
		}
	}
	flush()
}

func (c *session) desktopAction(cmd, id string) error {
	switch cmd {
	case "focus":
		return focusWindow(id)
	case "close":
		return closeWindow(id)
	}
	// Only things already offered to the phone can be started.
	for _, f := range c.srv.cfg.favourites() {
		if f.App != "" && f.App == id {
			return launchApp(id)
		}
	}
	if !c.srv.pc.known(id) {
		return errors.New("That app isn't on this PC any more.")
	}
	return launchApp(id)
}

func (c *session) saveFavourites(list []favourite) {
	clean, err := cleanFavourites(list, c.srv.pc.known, c.srv.cfg.favourites())
	if err == nil {
		err = c.srv.cfg.setFavourites(clean)
	}
	if err != nil {
		c.note(err.Error())
	}
	// Also after an error, so the phone shows what is really saved.
	c.srv.broadcast(map[string]any{"type": "favs", "list": c.srv.cfg.favourites()})
}
