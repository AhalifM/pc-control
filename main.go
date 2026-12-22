// PhonePad turns a phone on the same Wi-Fi into a trackpad, keyboard and
// media remote for this PC. The phone only needs a browser.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	appName     = "PhonePad"
	defaultPort = 8765
)

// config is what has to survive a restart so a paired phone stays paired.
type config struct {
	Token string `json:"token"`
	Port  int    `json:"port"`

	Shortcuts [shortcutSlots]shortcut `json:"shortcuts"`
	Prefs     *prefs                  `json:"prefs,omitempty"`

	Peers []peer `json:"pcs,omitempty"` // other PCs the phone can switch to

	// Kept on the PC so every paired phone shows the same launcher.
	Favourites []favourite `json:"favourites"`

	mu   sync.Mutex
	path string
}

func newToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func loadConfig(path string) (*config, error) {
	c := &config{path: path}
	b, err := os.ReadFile(path)
	if err == nil {
		// A damaged file is replaced below; the cost is re-scanning the code.
		_ = json.Unmarshal(b, c)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(c.Token) < 32 {
		c.Token = newToken()
	}
	if c.Port < 1024 || c.Port > 65535 {
		c.Port = defaultPort
	}
	c.tidyShortcuts()
	if c.Prefs != nil {
		c.Prefs.tidy()
	}
	if c.Favourites == nil {
		c.Favourites = defaultFavourites()
	}
	return c, c.save()
}

func (c *config) save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(c.path, b, 0o600)
}

func (c *config) token() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Token
}

func (c *config) favourites() []favourite {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := append([]favourite{}, c.Favourites...)
	for i := range out {
		if out[i].App != "" {
			out[i].Icon = iconKey(out[i].App)
		}
	}
	return out
}

func (c *config) setFavourites(f []favourite) error {
	c.mu.Lock()
	c.Favourites = f
	c.mu.Unlock()
	return c.save()
}

func (c *config) resetToken() error {
	c.mu.Lock()
	c.Token = newToken()
	c.mu.Unlock()
	return c.save()
}

// alreadyRunning reports whether PhonePad itself is what holds the port.
func alreadyRunning(port int) bool {
	client := http.Client{Timeout: time.Second}
	res, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/whoami", port))
	if err != nil {
		return false
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64))
	return strings.TrimSpace(string(b)) == appName
}

func dashboardURL(port int) string {
	return fmt.Sprintf("http://127.0.0.1:%d/local", port)
}

func run(background bool, cfgPath string) error {
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		return fmt.Errorf("could not read settings: %w", err)
	}

	var ln net.Listener
	for port := cfg.Port; port < cfg.Port+10; port++ {
		if alreadyRunning(port) {
			if !background {
				openURL(dashboardURL(port))
			}
			return nil
		}
		if ln, err = net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", port)); err == nil {
			cfg.Port = port
			break
		}
	}
	if ln == nil {
		return fmt.Errorf("could not open a network port: %w", err)
	}
	if err := cfg.save(); err != nil {
		return err
	}

	srv := newServer(cfg, newInjector())
	refreshAutostart()
	fmt.Printf("%s is running. Open %s to pair a phone.\n", appName, dashboardURL(cfg.Port))
	if !background {
		openURL(dashboardURL(cfg.Port))
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.serve(ln) }()
	return runUI(srv, errc)
}

func main() {
	background := flag.Bool("background", false, "start without opening the pairing page")
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	cfgPath := flag.String("config", filepath.Join(dir, appName, "config.json"), "settings file")
	helper := flag.Bool("media-helper", false, "internal: report volume and what is playing")
	flag.Parse()
	if *helper {
		runMediaHelper()
		return
	}
	if err := run(*background, *cfgPath); err != nil {
		showError(err.Error())
		os.Exit(1)
	}
}
