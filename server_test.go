package main

import (
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type fakeInput struct {
	mu  sync.Mutex
	log []string
}

func (f *fakeInput) add(format string, a ...any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, fmt.Sprintf(format, a...))
	return nil
}
func (f *fakeInput) Move(x, y int) error           { return f.add("move %d %d", x, y) }
func (f *fakeInput) Glide(x, y int) error          { return f.add("glide %d %d", x, y) }
func (f *fakeInput) Width() int                    { return 1920 }
func (f *fakeInput) Wheel(x, y int) error          { return f.add("wheel %d %d", x, y) }
func (f *fakeInput) Button(b string, d bool) error { return f.add("%s %v", b, d) }
func (f *fakeInput) Key(k string, d bool) error    { return f.add("%s %v", k, d) }
func (f *fakeInput) Text(s string) error           { return f.add("text %s", s) }

func (f *fakeInput) wait(t *testing.T, want ...string) {
	t.Helper()
	var got []string
	for range 100 {
		f.mu.Lock()
		got = append([]string(nil), f.log...)
		f.mu.Unlock()
		if reflect.DeepEqual(got, want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("got %q, want %q", got, want)
}

func start(t *testing.T) (*server, *fakeInput, *httptest.Server) {
	t.Helper()
	cfg, err := loadConfig(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	in := &fakeInput{}
	s := newServer(cfg, in)
	s.glide.spread = 0 // each move at once, so tests can name it
	s.med.command = func() *exec.Cmd { return nil }
	ts := httptest.NewServer(s.handler())
	t.Cleanup(ts.Close)
	return s, in, ts
}

func dial(t *testing.T, ts *httptest.Server, key string) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(ts.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.WriteJSON(map[string]string{"k": key})
	return c
}

func say(c *websocket.Conn, msgs ...string) {
	for _, m := range msgs {
		c.WriteMessage(websocket.TextMessage, []byte(m))
	}
}

func TestWrongKeyControlsNothing(t *testing.T) {
	_, in, ts := start(t)
	c := dial(t, ts, "nope")
	say(c, `["m",5,5]`)
	_, _, err := c.ReadMessage()
	if !websocket.IsCloseError(err, closeBadKey) {
		t.Fatalf("want close %d, got %v", closeBadKey, err)
	}
	in.wait(t)
}

func TestCombosWrapAndRelease(t *testing.T) {
	s, in, ts := start(t)
	c := dial(t, ts, s.cfg.token())
	say(c, `["k","t",["ctrl","shift"]]`, `["kd","alt"]`, `["k","tab",["alt"]]`, `["ku","alt"]`, `["k","x",["bogus"]]`)
	in.wait(t, "ctrl true", "shift true", "t true", "t false", "shift false", "ctrl false",
		"alt true", "tab true", "tab false", "alt false", "x true", "x false")
}

func TestDroppedPhoneLetsGo(t *testing.T) {
	s, in, ts := start(t)
	c := dial(t, ts, s.cfg.token())
	say(c, `["d","left",["ctrl"]]`)
	in.wait(t, "ctrl true", "left true")
	c.Close()
	in.wait(t, "ctrl true", "left true", "left false", "ctrl false")
}

func TestBadMessagesAreIgnored(t *testing.T) {
	s, in, ts := start(t)
	c := dial(t, ts, s.cfg.token())
	say(c, `{}`, `[]`, `nope`, `["m"]`, `["m","a",{}]`, `["u","left"]`, `["a","format-disk"]`, `["m",1e300,-3]`)
	in.wait(t, "move 0 0", "move 0 0", "move 20000 -3")
}

func TestUnpairDropsPhones(t *testing.T) {
	s, _, ts := start(t)
	old := s.cfg.token()
	c := dial(t, ts, old)
	var hello map[string]any
	if err := c.ReadJSON(&hello); err != nil {
		t.Fatal(err)
	}
	if err := s.unpairAll(); err != nil {
		t.Fatal(err)
	}
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		_, _, err := c.ReadMessage()
		if websocket.IsCloseError(err, closeBadKey) {
			break
		} else if err != nil {
			t.Fatalf("phone was not told to pair again: %v", err)
		}
	}
	if _, _, err := dial(t, ts, old).ReadMessage(); !websocket.IsCloseError(err, closeBadKey) {
		t.Fatalf("old key still works: %v", err)
	}
}

func TestPairingCode(t *testing.T) {
	s, _, ts := start(t)
	try := func(pin string) int {
		res, err := http.PostForm(ts.URL+"/api/pair", url.Values{"pin": {pin}})
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	pin := s.pin
	if try(pin) != 200 || try(pin) != 403 {
		t.Fatal("a code should work exactly once")
	}
	for range pinTries {
		try("bad")
	}
	if got := try(s.pin); got != 429 {
		t.Fatalf("guessing was not slowed down: %d", got)
	}
}

func TestPairingPageIsPrivate(t *testing.T) {
	s, _, _ := start(t)
	for _, c := range []struct {
		remote, host, method string
		header               bool
		want                 int
	}{
		{"127.0.0.1:5000", "127.0.0.1:8765", "GET", false, 200},
		{"192.168.1.9:5000", "127.0.0.1:8765", "GET", false, 403},  // a phone
		{"127.0.0.1:5000", "evil.example:8765", "GET", false, 403}, // DNS rebinding
		{"127.0.0.1:5000", "127.0.0.1:8765", "POST", false, 403},   // cross-site form
		{"8.8.8.8:5000", "127.0.0.1:8765", "GET", false, 403},      // the internet
	} {
		path := "/local/state"
		if c.method == "POST" {
			path = "/local/unpair"
		}
		r := httptest.NewRequest(c.method, path, nil)
		r.RemoteAddr, r.Host = c.remote, c.host
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%+v: got %d", c, w.Code)
		}
	}
}

func TestPairingSurvivesRestart(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x", "config.json")
	a, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := loadConfig(p)
	if a.Token != b.Token {
		t.Fatal("key changed")
	}
}

func TestOnlyWebLinksOpen(t *testing.T) {
	for in, ok := range map[string]bool{
		"example.com": true, "https://a.b/c?d=e&f": true, " http://x.org ": true,
		"file:///C:/x.exe": false, "calc.exe /c": false, "ms-settings:about": false, `https://a.b/" & calc`: false, "": false,
	} {
		if _, err := webURL(in); (err == nil) != ok {
			t.Errorf("%q: %v", in, err)
		}
	}
}

func TestHomeScreenIcon(t *testing.T) {
	_, _, ts := start(t)
	if !strings.Contains(string(webFile("remote.html")), `rel="apple-touch-icon" sizes="180x180" href="/apple-touch-icon.png"`) {
		t.Fatal("the phone page does not name the icon")
	}
	res, err := http.Get(ts.URL + "/apple-touch-icon.png")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	c, err := png.DecodeConfig(res.Body)
	if err != nil || c.Width != 180 || c.Height != 180 || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("%+v %v %s", c, err, res.Header.Get("Content-Type"))
	}
}

func TestStartAppsParsing(t *testing.T) {
	got := parseStartApps([]byte("\ufeff" + `[{"Name":"Café","AppID":"A.B_1!App"},{"Name":"Uninstall Thing","AppID":"x"},{"Name":"","AppID":"y"}]`))
	want := []installedApp{{ID: `shell:AppsFolder\A.B_1!App`, Name: "Café"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	if parseStartApps([]byte("oops")) != nil {
		t.Fatal("bad output should give nothing, so the shortcut scan takes over")
	}
}

func TestFavourites(t *testing.T) {
	known := func(id string) bool { return id == "app:ok" }
	old := []favourite{{Name: "Old", App: "app:old"}, {Name: "Old 2", App: "app:old2"}}
	got, err := cleanFavourites([]favourite{{Name: " Mail ", URL: "mail.example.com"}, {Name: "OK", App: "app:ok"}, {Name: "Old", App: "app:old"}, {Name: "2", App: "app:old2"}}, known, old)
	if err != nil || got[0].Name != "Mail" || got[0].URL != "https://mail.example.com" || len(got) != 4 {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []favourite{{Name: "x", App: `C:\evil.exe`}, {Name: "x", URL: "file:///c:/x.exe"}, {Name: " ", URL: "a.com"}} {
		if _, err := cleanFavourites([]favourite{bad}, known, old); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestLaunchOnlyOfferedApps(t *testing.T) {
	s, _, _ := start(t)
	c := &session{srv: s}
	if c.desktopAction("launch", `C:\Windows\System32\cmd.exe`) == nil {
		t.Fatal("started something that was never offered")
	}
}

func TestMediaHelperReportsAndObeys(t *testing.T) {
	in, stdin := io.Pipe()
	stdout, out := io.Pipe()
	state := mediaState{Volume: 10}
	done := make(chan bool)
	go func() {
		mediaHelper(in, out, func() mediaState { return state }, func(c mediaCommand) { state.Volume = *c.Volume })
		close(done)
	}()
	dec := json.NewDecoder(stdout)
	var got mediaState
	if dec.Decode(&got); got.Volume != 10 {
		t.Fatalf("%+v", got)
	}
	stdin.Write([]byte("{\"volume\":55}\n"))
	if dec.Decode(&got); got.Volume != 55 {
		t.Fatalf("%+v", got)
	}
	stdin.Close() // the parent quit
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("helper outlived its parent")
	}
}
