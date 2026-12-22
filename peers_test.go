package main

import (
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// startPeer runs a second PhonePad the way the app does, HTTPS included.
func startPeer(t *testing.T) (*server, *fakeInput, string) {
	t.Helper()
	s, in, _ := start(t)
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go s.serve(ln)
	return s, in, ln.Addr().String()
}

func pinOf(s *server) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pin
}

func dialVia(t *testing.T, base, key, pc string) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(base, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.WriteJSON(map[string]string{"k": key, "pc": pc})
	return c
}

func closeReason(t *testing.T, c *websocket.Conn) *websocket.CloseError {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(6 * time.Second))
	for {
		if _, _, err := c.ReadMessage(); err != nil {
			ce, ok := err.(*websocket.CloseError)
			if !ok {
				t.Fatalf("want a close message, got %v", err)
			}
			return ce
		}
	}
}

func TestPhoneControlsAnotherPC(t *testing.T) {
	hub, hubIn, ts := start(t)
	other, otherIn, addr := startPeer(t)

	phone := dial(t, ts, hub.cfg.token())
	say(phone, `["pc-add","`+addr+`","`+pinOf(other)+`"]`)
	next(t, phone, "pcs") // the empty list sent on connecting
	m := next(t, phone, "pcs")
	id, _ := m["added"].(string)
	if id == "" || len(m["list"].([]any)) != 1 {
		t.Fatalf("not added: %v", m)
	}
	if b, _ := json.Marshal(m); strings.Contains(string(b), other.cfg.token()) {
		t.Fatal("the other PC's key reached the phone")
	}
	say(phone, `["k","a",[]]`)
	hubIn.wait(t, "a true", "a false")

	far := dialVia(t, ts.URL, hub.cfg.token(), id)
	next(t, far, "pcs")
	next(t, far, "hello")
	say(far, `["k","b",[]]`, `["d","left",[]]`, `["p",7]`)
	otherIn.wait(t, "b true", "b false", "left true")
	hubIn.wait(t, "a true", "a false")

	// The page's settings follow the phone, so they stay with the main PC.
	say(far, `["a","prefs-set","{\"strip\":\"middle\"}"]`)
	for range 100 {
		if hub.cfg.prefs() != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if p := hub.cfg.prefs(); p == nil || p.Strip != "middle" || other.cfg.prefs() != nil {
		t.Fatalf("settings went to the wrong PC: %v %v", p, other.cfg.prefs())
	}

	// Leaving lets go of what was held on the other PC.
	far.Close()
	otherIn.wait(t, "b true", "b false", "left true", "left false")

	again, err := loadConfig(hub.cfg.path)
	if err != nil || len(again.peers()) != 1 {
		t.Fatalf("not kept: %v %v", again.peers(), err)
	}
}

func TestOtherPCOverRequests(t *testing.T) {
	hub, hubIn, ts := start(t)
	other, otherIn, addr := startPeer(t)
	id, err := hub.addPeer(addr, pinOf(other))
	if err != nil {
		t.Fatal(err)
	}
	code, link, _ := postLink(t, http.DefaultClient, ts.URL, "", `[{"k":"`+hub.cfg.token()+`","pc":"`+id+`"},["k","c",[]]]`)
	if code != 200 {
		t.Fatalf("got %d", code)
	}
	otherIn.wait(t, "c true", "c false")
	hubIn.wait(t)
	hub.endLink(link)
	code, _, _ = postLink(t, http.DefaultClient, ts.URL, "", `[{"k":"`+hub.cfg.token()+`","pc":"nope"}]`)
	if code != http.StatusBadGateway {
		t.Fatalf("an unknown PC gave %d", code)
	}
}

func TestMainPCNewsStaysOffOtherPCs(t *testing.T) {
	hub, _, ts := start(t)
	other, _, addr := startPeer(t)
	id, err := hub.addPeer(addr, pinOf(other))
	if err != nil {
		t.Fatal(err)
	}
	far := dialVia(t, ts.URL, hub.cfg.token(), id)
	next(t, far, "hello")
	hub.broadcast(map[string]string{"type": "note", "text": "main"})
	other.broadcast(map[string]string{"type": "note", "text": "other"})
	if m := next(t, far, "note"); m["text"] != "other" {
		t.Fatalf("got news from the wrong PC: %v", m)
	}
}

func TestAddingPCsIsChecked(t *testing.T) {
	hub, _, addr := startPeer(t)
	other, _, otherAddr := startPeer(t)
	for range 100 { // both have started
		hub.mu.Lock()
		ready := hub.cert != ""
		hub.mu.Unlock()
		if ready {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	wrong := "000000"
	if pinOf(other) == wrong {
		wrong = "111111"
	}
	for _, try := range [][3]string{
		{otherAddr, wrong, "code doesn't match"},
		{addr, pinOf(hub), "already using"},
		{"8.8.8.8", "123456", "isn't on your network"},
		{"http://x/y", "123456", "doesn't look right"},
		{"", "123456", "doesn't look right"},
		{"127.0.0.1:1", "123456", "Can't reach"},
	} {
		if _, err := hub.addPeer(try[0], try[1]); err == nil || !strings.Contains(err.Error(), try[2]) {
			t.Errorf("%q gave %v, want %q", try[0], err, try[2])
		}
	}
	if n := len(hub.cfg.peers()); n != 0 {
		t.Fatalf("%d PCs were added anyway", n)
	}
	a, _ := hub.addPeer(otherAddr, pinOf(other))
	b, err := hub.addPeer(otherAddr, pinOf(other))
	if err != nil || a != b || len(hub.cfg.peers()) != 1 {
		t.Fatalf("adding it twice made two: %q %q %v", a, b, err)
	}
}

func TestOtherPCThatRefusesOrChanges(t *testing.T) {
	hub, _, ts := start(t)
	other, _, addr := startPeer(t)
	id, err := hub.addPeer(addr, pinOf(other))
	if err != nil {
		t.Fatal(err)
	}

	// An impostor at the same address must never be sent the key.
	p, _ := hub.cfg.peer(id)
	real := p.Cert
	p.Cert = strings.Repeat("0", 64)
	if c, _, err := hub.dialPeer(p, "iPhone"); err == nil || !strings.Contains(err.Error(), "has changed") {
		if c != nil {
			c.Close()
		}
		t.Fatalf("accepted another certificate: %v", err)
	}
	p.Cert = real

	other.unpairAll()
	ce := closeReason(t, dialVia(t, ts.URL, hub.cfg.token(), id))
	if ce.Code != closeNoPeer || !strings.Contains(ce.Text, "unpaired") {
		t.Fatalf("got %v", ce)
	}
	hub.cfg.removePeer(id)
	if ce := closeReason(t, dialVia(t, ts.URL, hub.cfg.token(), id)); ce.Code != closeNoPeer || !strings.Contains(ce.Text, "removed") {
		t.Fatalf("got %v", ce)
	}
	// Without the main PC's key there is no way through to the others.
	if ce := closeReason(t, dialVia(t, ts.URL, "nope", id)); ce.Code != closeBadKey {
		t.Fatalf("got %v", ce)
	}
}

func TestCloseReasonFits(t *testing.T) {
	name := short(strings.Repeat("é", 63))
	for _, f := range []string{"Can't reach %s. Check that it's awake and PhonePad is running.", "%s was unpaired. Remove it, then add it again.", "%s has changed. If you set it up again, add it again."} {
		if n := len(strings.Replace(f, "%s", name, 1)); n > 123 {
			t.Errorf("%d bytes: %s", n, f)
		}
	}
}

func TestPinnedTakesOnlyTheFirst(t *testing.T) {
	var want string
	_, _, a := startPeer(t)
	_, _, b := startPeer(t)
	conf := pinned(&want)
	for i, addr := range []string{a, a, b} {
		c, err := tls.Dial("tcp", addr, conf)
		if err == nil {
			c.Close()
		}
		if (err == nil) != (i < 2) {
			t.Fatalf("connection %d: %v", i, err)
		}
	}
}
