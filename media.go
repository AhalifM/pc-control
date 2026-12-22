package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// mediaState is what the Media page shows. Volume is -1 when unknown.
type mediaState struct {
	Volume  int    `json:"volume"`
	Muted   bool   `json:"muted"`
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Playing bool   `json:"playing"`
}

type mediaCommand struct {
	Volume *int  `json:"volume,omitempty"`
	Mute   *bool `json:"mute,omitempty"`
}

// media talks to a second copy of PhonePad that does the low-level Windows
// audio calls. If one of those ever crashes, only the volume slider and song
// title go away; the remote keeps working.
type media struct {
	command  func() *exec.Cmd
	onChange func(mediaState)

	mu    sync.Mutex
	stdin io.WriteCloser
	state mediaState
	start sync.Once
}

func newMedia(onChange func(mediaState)) *media {
	return &media{onChange: onChange, state: mediaState{Volume: -1}, command: func() *exec.Cmd {
		exe, err := os.Executable()
		if err != nil {
			return nil
		}
		return hidden(exec.Command(exe, "-media-helper"))
	}}
}

func (m *media) current() mediaState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

func (m *media) set(s mediaState) {
	m.mu.Lock()
	changed := s != m.state
	m.state = s
	m.mu.Unlock()
	if changed {
		m.onChange(s)
	}
}

// ensure starts the helper the first time a phone connects.
func (m *media) ensure() {
	m.start.Do(func() {
		go func() {
			for try := range 5 {
				time.Sleep(time.Duration(try) * 2 * time.Second)
				m.runOnce()
				m.set(mediaState{Volume: -1})
			}
		}()
	})
}

func (m *media) runOnce() {
	cmd := m.command()
	if cmd == nil {
		return
	}
	in, err1 := cmd.StdinPipe()
	out, err2 := cmd.StdoutPipe()
	if err1 != nil || err2 != nil || cmd.Start() != nil {
		return
	}
	m.mu.Lock()
	m.stdin = in
	m.mu.Unlock()
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		s := mediaState{Volume: -1}
		if json.Unmarshal(lines.Bytes(), &s) == nil {
			m.set(s)
		}
	}
	m.mu.Lock()
	m.stdin = nil
	m.mu.Unlock()
	in.Close()
	cmd.Wait()
}

func (m *media) send(c mediaCommand) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stdin != nil {
		json.NewEncoder(m.stdin).Encode(c)
	}
}

// mediaHelper is the second copy's main loop. It ends when its parent does,
// because that closes stdin.
func mediaHelper(in io.Reader, out io.Writer, read func() mediaState, apply func(mediaCommand)) {
	commands := make(chan mediaCommand, 64)
	go func() {
		lines := bufio.NewScanner(in)
		for lines.Scan() {
			var c mediaCommand
			if json.Unmarshal(lines.Bytes(), &c) == nil {
				commands <- c
			}
		}
		close(commands)
	}()
	tick := time.NewTicker(700 * time.Millisecond)
	defer tick.Stop()
	last := mediaState{Volume: -2}
	for {
		if s := read(); s != last {
			last = s
			if json.NewEncoder(out).Encode(s) != nil {
				return
			}
		}
		select {
		case c, ok := <-commands:
			if !ok {
				return
			}
			apply(c)
		case <-tick.C:
		}
	}
}
