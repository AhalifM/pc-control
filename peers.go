package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

// A phone stays paired with one PC. That PC can pass everything the phone does
// on to other PCs running PhonePad, so switching needs no second pairing on the
// phone and no second certificate warning.

const (
	closeNoPeer  = 4002 // the reason says why the chosen PC can't be reached
	peerTimeout  = 2500 * time.Millisecond
	maxPeers     = 20
	maxPeerReply = 16 << 20 // app icons arrive in one message
)

// peer is another PC this one may control.
type peer struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Host  string `json:"host"` // the address that worked last
	Alt   string `json:"alt"`  // its name on the network, for when the address changes
	Port  int    `json:"port"`
	Token string `json:"token"` // never sent to a phone
	Cert  string `json:"cert"`  // fingerprint, so nothing else can pose as it
}

// device is what a PC tells its own network about itself.
type device struct {
	App  string `json:"app"`
	Name string `json:"name"`
	Alt  string `json:"alt"`
}

func (s *server) serveDevice(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(device{appName, s.name, localName()})
}

// ---- Saved PCs ----

func (c *config) peers() []peer {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]peer{}, c.Peers...)
}

func (c *config) peer(id string) (peer, bool) {
	for _, p := range c.peers() {
		if p.ID == id {
			return p, true
		}
	}
	return peer{}, false
}

// putPeer adds a PC, or updates it if it was added before.
func (c *config) putPeer(p peer) (string, error) {
	c.mu.Lock()
	for i, old := range c.Peers {
		if old.Cert == p.Cert {
			p.ID = old.ID
			c.Peers[i] = p
			c.mu.Unlock()
			return p.ID, c.save()
		}
	}
	if len(c.Peers) >= maxPeers {
		c.mu.Unlock()
		return "", errors.New("That's the most PCs PhonePad can keep. Remove one first.")
	}
	p.ID = newToken()[:12]
	c.Peers = append(c.Peers, p)
	c.mu.Unlock()
	return p.ID, c.save()
}

func (c *config) movePeer(id, host string) {
	c.mu.Lock()
	moved := false
	for i := range c.Peers {
		if c.Peers[i].ID == id && c.Peers[i].Host != host {
			c.Peers[i].Host, moved = host, true
		}
	}
	c.mu.Unlock()
	if moved {
		c.save()
	}
}

func (c *config) removePeer(id string) error {
	c.mu.Lock()
	var keep []peer
	for _, p := range c.Peers {
		if p.ID != id {
			keep = append(keep, p)
		}
	}
	c.Peers = keep
	c.mu.Unlock()
	return c.save()
}

// ---- Reaching them ----

// localDialer only connects within this PC's own network, whatever a name
// turns out to stand for.
var localDialer = &net.Dialer{
	Timeout: peerTimeout,
	Control: func(_, address string, _ syscall.RawConn) error {
		if !onLocalNetwork(address) {
			return errNotLocal
		}
		return nil
	},
}

var (
	errNotLocal  = errors.New("not on this network")
	errWrongCert = errors.New("a different certificate")
)

func fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// pinned accepts exactly one certificate. The PCs make their own, so there is
// no authority to ask; what matters is that it is still the same PC. While
// adding a PC, want is empty and takes the first certificate it sees.
func pinned(want *string) *tls.Config {
	var mu sync.Mutex
	return &tls.Config{
		InsecureSkipVerify: true, // replaced by the check below
		VerifyConnection: func(cs tls.ConnectionState) error {
			mu.Lock()
			defer mu.Unlock()
			got := fingerprint(cs.PeerCertificates[0].Raw)
			if *want == "" {
				*want = got
			}
			if !same(got, *want) {
				return errWrongCert
			}
			return nil
		},
	}
}

// dialPeer connects to a PC as a phone would, trying its last address and its
// name at once. It returns the PC's first message, which proves it accepted us.
func (s *server) dialPeer(p peer, agent string) (*websocket.Conn, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), peerTimeout)
	defer cancel()
	hosts := []string{p.Host}
	if p.Alt != "" && p.Alt != p.Host {
		hosts = append(hosts, p.Alt)
	}
	type result struct {
		conn  *websocket.Conn
		first []byte
		err   error
	}
	results := make(chan result, len(hosts))
	for _, host := range hosts {
		go func() {
			cert := p.Cert
			d := websocket.Dialer{NetDialContext: localDialer.DialContext, TLSClientConfig: pinned(&cert), HandshakeTimeout: peerTimeout}
			conn, _, err := d.DialContext(ctx, "wss://"+net.JoinHostPort(host, strconv.Itoa(p.Port))+"/ws", http.Header{"User-Agent": {agent}})
			if err != nil {
				results <- result{err: err}
				return
			}
			conn.SetReadLimit(maxPeerReply)
			conn.SetWriteDeadline(time.Now().Add(peerTimeout))
			conn.WriteJSON(map[string]any{"k": p.Token, "via": true})
			conn.SetReadDeadline(time.Now().Add(peerTimeout))
			_, first, err := conn.ReadMessage()
			if err != nil {
				conn.Close()
				conn = nil
			}
			results <- result{conn, first, err}
		}()
	}
	var refused, changed bool
	for i := range hosts {
		r := <-results
		if r.err == nil {
			go func() { // close the slower one if it also gets through
				for range len(hosts) - i - 1 {
					if late := <-results; late.conn != nil {
						late.conn.Close()
					}
				}
			}()
			if a, ok := r.conn.RemoteAddr().(*net.TCPAddr); ok {
				s.cfg.movePeer(p.ID, a.IP.String())
			}
			return r.conn, r.first, nil
		}
		refused = refused || websocket.IsCloseError(r.err, closeBadKey)
		changed = changed || errors.Is(r.err, errWrongCert)
	}
	switch {
	case refused:
		return nil, nil, fmt.Errorf("%s was unpaired. Remove it, then add it again.", short(p.Name))
	case changed:
		return nil, nil, fmt.Errorf("%s has changed. If you set it up again, add it again.", short(p.Name))
	}
	return nil, nil, fmt.Errorf("Can't reach %s. Check that it's awake and PhonePad is running.", short(p.Name))
}

// short keeps a close reason within the 123 bytes a WebSocket allows.
func short(name string) string {
	if r := []rune(name); len(r) > 15 {
		return string(r[:15]) + "…"
	}
	return name
}

// connectPeer joins this phone to the PC it chose.
func (c *session) connectPeer(agent string) error {
	p, ok := c.srv.cfg.peer(c.pc)
	if !ok {
		return errors.New("That PC was removed. Choose another one.")
	}
	conn, first, err := c.srv.dialPeer(p, agent)
	if err != nil {
		return err
	}
	c.remote, c.first = conn, first
	return nil
}

// relay passes on what the other PC says until either side leaves.
func (c *session) relay() {
	for {
		// It answers the phone's pings, so silence means it left.
		c.remote.SetReadDeadline(time.Now().Add(phoneIdle))
		_, data, err := c.remote.ReadMessage()
		if err != nil {
			break
		}
		c.send(json.RawMessage(data))
	}
	c.remote.Close()
	if c.conn == nil {
		c.srv.endLink(c.link)
		return
	}
	// The phone reconnects by itself, and is told then if the PC is really gone.
	c.closeWith(websocket.CloseGoingAway, "")
}

func (c *session) forward(data []byte) {
	c.remote.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if c.remote.WriteMessage(websocket.TextMessage, data) != nil {
		c.remote.Close()
	}
}

// ---- What the phone can ask ----

func (c *session) sendPeers(added string) {
	type entry struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	list := []entry{}
	for _, p := range c.srv.cfg.peers() {
		list = append(list, entry{p.ID, p.Name})
	}
	c.send(map[string]any{"type": "pcs", "me": c.srv.name, "list": list, "added": added, "prefs": c.srv.cfg.prefs()})
}

func (c *session) peerCommand(cmd, a, b string) {
	switch cmd {
	case "pc-find":
		c.once(2, func() { c.send(map[string]any{"type": "found", "list": c.srv.find()}) })
	case "pc-add":
		c.once(3, func() {
			id, err := c.srv.addPeer(a, b)
			if err != nil {
				c.send(map[string]string{"type": "pcerr", "text": err.Error()})
				return
			}
			c.sendPeers(id)
		})
	case "pc-remove":
		if err := c.srv.cfg.removePeer(a); err != nil {
			c.send(map[string]string{"type": "pcerr", "text": err.Error()})
			return
		}
		c.sendPeers("")
	}
}

// addPeer pairs this PC with another one, using the code that PC shows.
func (s *server) addPeer(address, pin string) (string, error) {
	host, port := strings.TrimSpace(address), defaultPort
	if h, p, err := net.SplitHostPort(host); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("That address doesn't look right.")
		}
		host, port = h, n
	}
	if host == "" || strings.ContainsAny(host, "/?#@: ") {
		return "", errors.New("That address doesn't look right. It should look like 192.168.1.20.")
	}
	var cert string
	tr := &http.Transport{DialContext: localDialer.DialContext, TLSClientConfig: pinned(&cert)}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	base := "https://" + net.JoinHostPort(host, strconv.Itoa(port))

	res, err := client.Get(base + "/api/device")
	if err != nil {
		if errors.Is(err, errNotLocal) {
			return "", errors.New("That address isn't on your network.")
		}
		return "", errors.New("Can't reach that PC. Check that PhonePad is running there and allowed in Windows Firewall.")
	}
	var d device
	err = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&d)
	res.Body.Close()
	if err != nil || d.App != appName || d.Name == "" {
		return "", errors.New("That PC needs the newest PhonePad. Copy PhonePad.exe over from this one.")
	}
	s.mu.Lock()
	self := cert == s.cert
	s.mu.Unlock()
	if self {
		return "", errors.New("That's the PC you're already using.")
	}

	res, err = client.PostForm(base+"/api/pair", url.Values{"pin": {pin}})
	if err != nil {
		return "", errors.New("Lost the connection to that PC. Try again.")
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	switch {
	case res.StatusCode == http.StatusTooManyRequests:
		return "", errors.New("Too many tries. Wait 30 seconds, then use the new code on that PC.")
	case res.StatusCode != http.StatusOK || len(body) < 32:
		return "", errors.New("That code doesn't match the one on that PC.")
	}
	return s.cfg.putPeer(peer{Name: d.Name, Host: host, Alt: d.Alt, Port: port, Token: string(body), Cert: cert})
}

type foundPeer struct {
	Host string `json:"host"`
	Name string `json:"name"`
}

// findPeers asks every address on this PC's own network whether it is PhonePad.
func findPeers() []foundPeer {
	client := &http.Client{Timeout: 900 * time.Millisecond, Transport: &http.Transport{DialContext: localDialer.DialContext, DisableKeepAlives: true}}
	found := []foundPeer{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, host := range neighbours() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := client.Get(fmt.Sprintf("http://%s:%d/api/device", host, defaultPort))
			if err != nil {
				return
			}
			defer res.Body.Close()
			var d device
			if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&d) == nil && d.App == appName && d.Name != "" {
				mu.Lock()
				found = append(found, foundPeer{host, d.Name})
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found
}

// neighbours lists the other addresses near this PC's own, at most 254 for each
// network it is on.
func neighbours() []string {
	var out []string
	own, seen := map[string]bool{}, map[string]bool{}
	var nets []*net.IPNet
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil {
				continue
			}
			own[n.IP.String()] = true
			if !isVirtual(i.Name) && !n.IP.IsLinkLocalUnicast() {
				nets = append(nets, n)
			}
		}
	}
	for _, n := range nets {
		ip := n.IP.To4()
		for last := 1; last < 255; last++ {
			a := net.IPv4(ip[0], ip[1], ip[2], byte(last))
			if h := a.String(); n.Contains(a) && !own[h] && !seen[h] {
				seen[h] = true
				out = append(out, h)
			}
		}
	}
	return out
}
