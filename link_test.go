package main

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func postLink(t *testing.T, client *http.Client, base, id, body string) (int, string, []any) {
	t.Helper()
	r, _ := http.NewRequest("POST", base+"/api/link", strings.NewReader(body))
	if id != "" {
		r.Header.Set("X-Link", id)
	}
	res, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out []any
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, res.Header.Get("X-Link"), out
}

func TestLinkControlsAndAnswers(t *testing.T) {
	s, in, ts := start(t)
	hello := fmt.Sprintf(`[{"k":%q}]`, s.cfg.token())
	code, id, out := postLink(t, http.DefaultClient, ts.URL, "", hello)
	if code != 200 || id == "" || len(out) != 4 || out[1].(map[string]any)["width"] != 1920.0 {
		t.Fatalf("hello: %d %q %v", code, id, out)
	}
	code, _, out = postLink(t, http.DefaultClient, ts.URL, id, `[["g",3,-4],["p",1],["d","left",[]]]`)
	if code != 200 || fmt.Sprint(out) != "[[p 1]]" {
		t.Fatalf("batch: %d %v", code, out)
	}
	in.wait(t, "glide 3 -4", "left true")
	if err := s.unpairAll(); err != nil {
		t.Fatal(err)
	}
	in.wait(t, "glide 3 -4", "left true", "left false")
	if code, _, _ = postLink(t, http.DefaultClient, ts.URL, id, `[["g",1,1]]`); code != 410 {
		t.Fatalf("unpaired link still open: %d", code)
	}
	if code, _, _ = postLink(t, http.DefaultClient, ts.URL, "", hello); code != 401 {
		t.Fatalf("old key still works: %d", code)
	}
	in.wait(t, "glide 3 -4", "left true", "left false")
}

func TestSilentLinkLetsGo(t *testing.T) {
	s, in, ts := start(t)
	s.linkIdle = 50 * time.Millisecond
	_, id, _ := postLink(t, http.DefaultClient, ts.URL, "", fmt.Sprintf(`[{"k":%q},["kd","alt"]]`, s.cfg.token()))
	in.wait(t, "alt true", "alt false")
	if code, _, _ := postLink(t, http.DefaultClient, ts.URL, id, `[]`); code != 410 {
		t.Fatalf("want 410, got %d", code)
	}
}

func TestHTTPAndHTTPSShareThePort(t *testing.T) {
	cfg, err := loadConfig(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	in := &fakeInput{}
	s := newServer(cfg, in)
	s.glide.spread = 0
	s.med.command = func() *exec.Cmd { return nil }
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- s.serve(ln) }()
	t.Cleanup(func() { ln.Close(); <-ended })

	insecure := &tls.Config{InsecureSkipVerify: true} // as after accepting the warning
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: insecure.Clone(), ForceAttemptHTTP2: true}}
	defer client.CloseIdleConnections()
	for _, scheme := range []string{"http", "https"} {
		res, err := client.Get(scheme + "://" + ln.Addr().String() + "/api/whoami")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(b) != appName {
			t.Fatalf("%s: %q", scheme, b)
		}
	}
	base := "https://" + ln.Addr().String()
	if code, _, _ := postLink(t, client, base, "", fmt.Sprintf(`[{"k":%q},["g",1,2]]`, cfg.token())); code != 200 {
		t.Fatalf("link over HTTPS: %d", code)
	}
	d := websocket.Dialer{TLSClientConfig: insecure}
	c, _, err := d.Dial("wss://"+ln.Addr().String()+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	in.wait(t, "glide 1 2")
	c.WriteJSON(map[string]string{"k": cfg.token()})
	say(c, `["g",5,6]`)
	in.wait(t, "glide 1 2", "glide 5 6")

	a, err := loadCert(filepath.Dir(cfg.path))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := loadCert(filepath.Dir(cfg.path))
	if a.Leaf.IsCA || !a.Leaf.Equal(b.Leaf) {
		t.Fatal("the certificate should be kept, and never be an authority")
	}
}
