package main

import (
	"encoding/json"
	"net/http"
	"time"
)

// A link is a session carried by ordinary requests. iPhones refuse secure
// WebSockets to a PC whose certificate was only accepted on the warning page,
// but allow requests. The phone sends one batch at a time, which keeps order,
// and each response carries whatever the PC had to say.

func (s *server) serveLink(w http.ResponseWriter, r *http.Request) {
	var batch []json.RawMessage
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&batch) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	id := r.Header.Get("X-Link")
	var c *session
	if id == "" {
		var hello greeting
		if len(batch) > 0 {
			json.Unmarshal(batch[0], &hello)
			batch = batch[1:]
		}
		id = newToken()
		c = &session{srv: s, keys: map[string]bool{}, buttons: map[string][]string{}, link: id, pc: hello.PC, via: hello.Via}
		// Checked and registered together, so an unpair cannot slip in between.
		s.mu.Lock()
		if !same(hello.Key, s.cfg.token()) {
			s.mu.Unlock()
			http.Error(w, "pair again", http.StatusUnauthorized)
			return
		}
		s.clients[c] = deviceName(r.UserAgent())
		s.links[id] = c
		c.idle = time.AfterFunc(s.linkIdle, func() { s.endLink(id) })
		s.mu.Unlock()
		if c.pc != "" {
			c.linkMu.Lock()
			err := c.connectPeer(r.UserAgent())
			c.linkMu.Unlock()
			if err != nil {
				s.endLink(id)
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
		}
		c.hello()
	} else {
		s.mu.Lock()
		c = s.links[id]
		s.mu.Unlock()
	}
	if c == nil {
		http.Error(w, "link ended", http.StatusGone)
		return
	}

	c.linkMu.Lock()
	defer c.linkMu.Unlock()
	if c.ended {
		http.Error(w, "link ended", http.StatusGone)
		return
	}
	c.idle.Reset(s.linkIdle)
	for _, m := range batch {
		c.handle(m)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Link", id)
	json.NewEncoder(w).Encode(c.takeOutbox())
}

// endLink forgets a phone and lets go of whatever it was holding.
func (s *server) endLink(id string) {
	s.mu.Lock()
	c := s.links[id]
	delete(s.links, id)
	delete(s.clients, c)
	s.mu.Unlock()
	if c == nil {
		return
	}
	// Waits for a batch in progress, so nothing is pressed after the release.
	c.linkMu.Lock()
	defer c.linkMu.Unlock()
	c.ended = true
	c.idle.Stop()
	c.releaseAll()
}
