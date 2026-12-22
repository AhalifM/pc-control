package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Phones only share their motion sensors with HTTPS pages, so PhonePad also
// speaks HTTPS, on the same port so one firewall rule covers both.

// loadCert reads this PC's own certificate, making one if it is missing or
// about to expire. It is kept because phones remember having accepted it.
func loadCert(dir string) (tls.Certificate, error) {
	path := filepath.Join(dir, "cert.pem")
	if b, err := os.ReadFile(path); err == nil {
		if c, err := tls.X509KeyPair(b, b); err == nil && time.Until(c.Leaf.NotAfter) > 30*24*time.Hour {
			return c, nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, err
	}
	// Not a certificate authority: accepting it can never vouch for other sites.
	t := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: appName},
		NotBefore:    time.Now().Add(-24 * time.Hour),
		NotAfter:     time.Now().Add(396 * 24 * time.Hour), // iOS rejects long-lived ones
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},

		BasicConstraintsValid: true,
	}
	for _, a := range lanAddresses() {
		if ip := net.ParseIP(a.Host); ip != nil {
			t.IPAddresses = append(t.IPAddresses, ip)
		} else {
			t.DNSNames = append(t.DNSNames, a.Host)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	b := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})...)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(b, b)
}

// serve answers HTTP and HTTPS on one listener until it fails.
func (s *server) serve(ln net.Listener) error {
	cert, err := loadCert(filepath.Dir(s.cfg.path))
	if err != nil {
		// Everything except pointing still works without it.
		log.Printf("no HTTPS: %v", err)
		return http.Serve(ln, s.handler())
	}
	s.mu.Lock()
	s.cert = fingerprint(cert.Certificate[0])
	s.mu.Unlock()
	done := make(chan struct{})
	defer close(done)
	plain := &chanListener{ln.Addr(), make(chan net.Conn), done}
	secure := &chanListener{ln.Addr(), make(chan net.Conn), done}
	go http.Serve(plain, s.handler())
	go (&http.Server{
		Handler:   s.handler(),
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}},
		ErrorLog:  log.New(io.Discard, "", 0), // every phone that has yet to accept the certificate
	}).ServeTLS(secure, "", "")

	for {
		c, err := ln.Accept()
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Temporary() {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return err
		}
		go func() {
			// A TLS connection always opens with byte 22; an HTTP one never does.
			first := make([]byte, 1)
			c.SetReadDeadline(time.Now().Add(30 * time.Second))
			if _, err := io.ReadFull(c, first); err != nil {
				c.Close()
				return
			}
			c.SetReadDeadline(time.Time{})
			to := plain
			if first[0] == 22 {
				to = secure
			}
			select {
			case to.conns <- &peekedConn{Conn: c, first: first}:
			case <-done:
				c.Close()
			}
		}()
	}
}

type chanListener struct {
	addr  net.Addr
	conns chan net.Conn
	done  chan struct{}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *chanListener) Close() error   { return nil }
func (l *chanListener) Addr() net.Addr { return l.addr }

// peekedConn gives back the byte that was read to tell the protocols apart.
type peekedConn struct {
	net.Conn
	first []byte
}

func (c *peekedConn) Read(b []byte) (int, error) {
	if len(c.first) > 0 && len(b) > 0 {
		n := copy(b, c.first)
		c.first = c.first[n:]
		return n, nil
	}
	return c.Conn.Read(b)
}
