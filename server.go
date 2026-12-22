package main

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"rsc.io/qr"
)

//go:embed web
var web embed.FS

func webFile(name string) []byte {
	b, err := web.ReadFile("web/" + name)
	if err != nil {
		panic(err) // built without its own pages
	}
	return b
}

const (
	pinTries    = 5
	pinCooldown = 30 * time.Second
	closeBadKey = 4001
	phoneIdle   = 7 * time.Second
)

type server struct {
	name string // what phones and other PCs call this one
	cfg  *config
	inj  injector
	pc   desktop
	med  *media

	inputMu sync.Mutex // one phone's key combo must not interleave with another's
	glide   glider

	mu       sync.Mutex
	pin      string
	pinFails int
	pinUntil time.Time
	clients  map[*session]string
	links    map[string]*session
	linkIdle time.Duration
	cert     string // fingerprint of this PC's own

	openApp func(id string) error
	find    func() []foundPeer

	outputs   func() ([]output, error)
	useOutput func(id string) error
}

func newServer(cfg *config, inj injector) *server {
	s := &server{cfg: cfg, inj: inj, pin: newPIN(), clients: map[*session]string{},
		links: map[string]*session{}, linkIdle: phoneIdle,
		openApp: openApp,
		outputs: soundOutputs, useOutput: useSoundOutput}
	s.glide = glider{inj: inj, mu: &s.inputMu, spread: glideSpread}
	s.name, _ = os.Hostname()
	s.find = findPeers
	s.med = newMedia(func(m mediaState) { s.broadcast(mediaMessage(m)) })
	return s
}

func newPIN() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", n.Int64())
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.serveRemote)
	mux.HandleFunc("GET /apple-touch-icon.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(webFile("icon.png")) // made from web/icon.svg; the phone rounds its corners
	})
	mux.HandleFunc("GET /api/whoami", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, appName) })
	mux.HandleFunc("GET /api/device", s.serveDevice)
	mux.HandleFunc("POST /api/pair", s.servePair)
	mux.HandleFunc("GET /ws", s.serveWS)
	mux.HandleFunc("POST /api/link", s.serveLink)
	for name, kind := range map[string]string{
		"remote.css": "text/css", "remote.js": "text/javascript", "theme.css": "text/css", "saira.woff2": "font/woff2",
	} {
		body := webFile(name)
		mux.HandleFunc("GET /"+name, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", kind)
			w.Header().Set("Cache-Control", "no-cache") // a new version must reach phones at once
			w.Write(body)
		})
	}

	mux.HandleFunc("GET /local", s.local(func(w http.ResponseWriter, _ *http.Request) { page(w, webFile("dashboard.html")) }))
	mux.HandleFunc("GET /local/state", s.local(s.serveState))
	mux.HandleFunc("GET /local/qr.svg", s.local(s.serveQR))
	mux.HandleFunc("POST /local/autostart", s.local(func(w http.ResponseWriter, r *http.Request) {
		s.reply(w, setAutostart(r.FormValue("on") == "true"))
	}))
	mux.HandleFunc("POST /local/firewall", s.local(func(w http.ResponseWriter, _ *http.Request) {
		s.reply(w, allowFirewall(s.cfg.Port))
	}))
	mux.HandleFunc("POST /local/unpair", s.local(func(w http.ResponseWriter, _ *http.Request) {
		s.reply(w, s.unpairAll())
	}))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !onLocalNetwork(r.RemoteAddr) {
			http.Error(w, "PhonePad only accepts devices on the same network.", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})
}

func page(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(body)
}

func fromThisPC(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && net.ParseIP(host).IsLoopback()
}

// local guards the pairing page, which shows the secret. The Host check stops
// a website from reaching it through DNS rebinding; the header stops
// cross-site form posts.
func (s *server) local(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		okHost := err == nil && (host == "127.0.0.1" || host == "localhost")
		if !fromThisPC(r) || !okHost || (r.Method == http.MethodPost && r.Header.Get("X-PhonePad") == "") {
			http.Error(w, "This page only opens on the PC itself.", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

func (s *server) reply(w http.ResponseWriter, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) serveRemote(w http.ResponseWriter, r *http.Request) {
	if fromThisPC(r) && r.URL.RawQuery == "" {
		http.Redirect(w, r, "/local", http.StatusFound)
		return
	}
	page(w, webFile("remote.html"))
}

func (s *server) serveState(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	phones := []string{}
	for _, name := range s.clients {
		phones = append(phones, name)
	}
	pin := s.pin
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"name": s.name, "port": s.cfg.Port, "pin": pin, "phones": phones,
		"addresses": lanAddresses(), "autostart": autostartEnabled(),
	})
}

func (s *server) serveQR(w http.ResponseWriter, r *http.Request) {
	host := r.FormValue("host")
	known := false
	for _, a := range lanAddresses() {
		known = known || a.Host == host
	}
	if !known {
		http.Error(w, "unknown address", http.StatusBadRequest)
		return
	}
	code, err := qr.Encode(fmt.Sprintf("http://%s:%d/?k=%s", host, s.cfg.Port, s.cfg.token()), qr.M)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var path strings.Builder
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&path, "M%d %dh1v1h-1z", x, y)
			}
		}
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-4 -4 %d %d" shape-rendering="crispEdges"><path fill="#fff" d="M-4-4h%dv%dh-%dz"/><path d="%s"/></svg>`,
		code.Size+8, code.Size+8, code.Size+8, code.Size+8, code.Size+8, path.String())
}

// servePair swaps the six-digit code shown on the PC for the long-lived key.
func (s *server) servePair(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	pin := r.FormValue("pin")
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().Before(s.pinUntil) {
		http.Error(w, "Too many tries. Wait 30 seconds, then use the new code on your PC.", http.StatusTooManyRequests)
		return
	}
	if !same(pin, s.pin) {
		s.pinFails++
		if s.pinFails >= pinTries {
			s.pinFails, s.pin, s.pinUntil = 0, newPIN(), time.Now().Add(pinCooldown)
		}
		http.Error(w, "That code doesn't match the one on your PC.", http.StatusForbidden)
		return
	}
	s.pinFails, s.pin = 0, newPIN()
	fmt.Fprint(w, s.cfg.token())
}

// broadcast sends this PC's news to every phone controlling it, without letting
// a slow one hold up the rest.
func (s *server) broadcast(v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.clients {
		if c.pc == "" {
			go c.send(v)
		}
	}
}

func mediaMessage(m mediaState) any {
	return struct {
		Type string `json:"type"`
		mediaState
	}{"media", m}
}

func (s *server) unpairAll() error {
	err := s.cfg.resetToken()
	s.mu.Lock()
	s.pin = newPIN()
	var links []string
	for id := range s.links {
		links = append(links, id)
	}
	for c := range s.clients {
		if c.conn != nil {
			c.reject()
		}
	}
	s.mu.Unlock()
	for _, id := range links {
		s.endLink(id)
	}
	return err
}

func deviceName(ua string) string {
	for _, d := range []string{"iPhone", "iPad", "Android"} {
		if strings.Contains(ua, d) {
			return d
		}
	}
	return "Browser"
}

var upgrader = websocket.Upgrader{
	// The key in the first message is the access check, and the page may connect
	// by PC name after being loaded by address.
	CheckOrigin: func(*http.Request) bool { return true },
}

func (s *server) serveWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(256 << 10)
	c := &session{srv: s, conn: conn, keys: map[string]bool{}, buttons: map[string][]string{}}

	var hello greeting
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if conn.ReadJSON(&hello) != nil {
		return
	}
	c.pc, c.via = hello.PC, hello.Via
	// Checked and registered together, so an unpair cannot slip in between.
	s.mu.Lock()
	if !same(hello.Key, s.cfg.token()) {
		s.mu.Unlock()
		c.reject()
		return
	}
	s.clients[c] = deviceName(r.UserAgent())
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.clients, c)
		s.mu.Unlock()
		c.releaseAll()
	}()

	if c.pc != "" {
		if err := c.connectPeer(r.UserAgent()); err != nil {
			c.closeWith(closeNoPeer, err.Error())
			return
		}
	}
	c.hello()
	for {
		// The phone pings every two seconds, so silence means it left. Without
		// this, a drag could stay held after Wi-Fi drops.
		conn.SetReadDeadline(time.Now().Add(phoneIdle))
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		c.handle(data)
	}
}
