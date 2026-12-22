package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"sync"
	"time"
)

// openWindow is one window on the PC's taskbar.
type openWindow struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	App    string `json:"app"`
	Active bool   `json:"active"`
	Icon   string `json:"icon"`

	iconSource string // what to load the icon from
	store      bool   // a Store app, whose .exe has no icon of its own
}

type installedApp struct {
	ID   string `json:"id"` // something Windows can open: a shortcut or shell:AppsFolder entry
	Name string `json:"name"`
	Icon string `json:"icon"`
}

// favourite is a launcher tile: an app (App set) or a website (URL set).
type favourite struct {
	Name string `json:"name"`
	App  string `json:"app,omitempty"`
	URL  string `json:"url,omitempty"`
	Icon string `json:"icon,omitempty"`
}

const (
	maxFavourites = 24
	appsFolder    = `shell:AppsFolder\` // where Windows keeps every Start menu app
)

func defaultFavourites() []favourite {
	return []favourite{
		{Name: "YouTube", URL: "https://www.youtube.com"},
		{Name: "Netflix", URL: "https://www.netflix.com"},
		{Name: "Google", URL: "https://www.google.com"},
	}
}

func iconKey(source string) string {
	h := fnv.New64a()
	h.Write([]byte(source))
	return fmt.Sprintf("%x", h.Sum64())
}

// desktop caches the slow parts of looking at the PC: apps and icons.
type desktop struct {
	mu      sync.Mutex
	apps    []installedApp
	appsAt  time.Time
	icons   map[string]string // source -> data URL, "" when there is none
	loading sync.Mutex
}

func (d *desktop) icon(source string) string {
	d.mu.Lock()
	data, ok := d.icons[source]
	d.mu.Unlock()
	if ok {
		return data
	}
	if png := loadIcon(source); len(png) > 0 {
		data = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	}
	d.mu.Lock()
	if d.icons == nil {
		d.icons = map[string]string{}
	}
	d.icons[source] = data
	d.mu.Unlock()
	return data
}

func (d *desktop) installed() []installedApp {
	d.loading.Lock() // one slow scan at a time
	defer d.loading.Unlock()
	d.mu.Lock()
	apps, fresh := d.apps, time.Since(d.appsAt) < 5*time.Minute
	d.mu.Unlock()
	if fresh && len(apps) > 0 {
		return apps
	}
	apps = listApps()
	for i := range apps {
		apps[i].Icon = iconKey(apps[i].ID)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.apps, d.appsAt = apps, time.Now()
	return apps
}

func (d *desktop) known(id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, a := range d.apps {
		if a.ID == id {
			return true
		}
	}
	return false
}

// windows lists what is open and says where each icon comes from.
func (d *desktop) windows() []openWindow {
	list := listWindows()
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range list {
		w := &list[i]
		if w.store {
			w.iconSource = ""
			for _, a := range d.apps {
				if strings.EqualFold(a.Name, w.App) || strings.EqualFold(a.Name, w.Title) {
					w.iconSource, w.App = a.ID, a.Name
					break
				}
			}
		}
		if w.iconSource != "" {
			w.Icon = iconKey(w.iconSource)
		}
	}
	return list
}

func windowOpen(id string) bool {
	for _, w := range listWindows() {
		if w.ID == id {
			return true
		}
	}
	return false
}

// parseStartApps reads the JSON that PowerShell's Get-StartApps produces.
func parseStartApps(b []byte) []installedApp {
	var raw []struct{ Name, AppID string }
	b = []byte(strings.TrimPrefix(strings.TrimSpace(string(b)), "\ufeff"))
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	var out []installedApp
	for _, a := range raw {
		if a.Name != "" && a.AppID != "" && !boring(a.Name) {
			out = append(out, installedApp{ID: appsFolder + a.AppID, Name: a.Name})
		}
	}
	return out
}

// boring hides Start menu entries nobody launches from the sofa.
func boring(name string) bool {
	n := strings.ToLower(name)
	for _, w := range []string{"uninstall", "readme", "release notes", "documentation"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

func cleanFavourites(in []favourite, known func(string) bool, old []favourite) ([]favourite, error) {
	if len(in) > maxFavourites {
		return nil, fmt.Errorf("You can have up to %d favourites.", maxFavourites)
	}
	for _, f := range old { // an app that was fine before stays fine
		if f.App != "" {
			was, prev := f.App, known
			known = func(id string) bool { return id == was || prev(id) }
		}
	}
	out := []favourite{}
	for _, f := range in {
		name := []rune(strings.TrimSpace(f.Name))
		if len(name) == 0 {
			return nil, errors.New("Give the favourite a name.")
		}
		clean := favourite{Name: string(name[:min(len(name), 40)])}
		if f.App != "" {
			if !known(f.App) {
				return nil, errors.New("That app isn't on this PC any more.")
			}
			clean.App = f.App
		} else {
			u, err := webURL(f.URL)
			if err != nil {
				return nil, err
			}
			clean.URL = u
		}
		out = append(out, clean)
	}
	return out, nil
}
