package main

import (
	"errors"
	"slices"
)

// output is one place the PC can play sound.
type output struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	On   bool   `json:"on"` // the PC plays through this one now
}

var errOutputs = errors.New("Couldn't read the sound outputs on the PC. Try again.")

func (s *server) sendOutputs(c *session, changed bool) error {
	list, err := s.outputs()
	if err != nil {
		return errOutputs
	}
	c.send(map[string]any{"type": "audio", "list": list, "changed": changed})
	return nil
}

func (s *server) setOutput(c *session, id string) error {
	list, err := s.outputs()
	if err != nil {
		return errOutputs
	}
	if !slices.ContainsFunc(list, func(o output) bool { return o.ID == id }) {
		s.sendOutputs(c, false)
		return errors.New("That output isn't connected to the PC any more.")
	}
	if s.useOutput(id) != nil {
		return errors.New("Windows couldn't switch to that output.")
	}
	return s.sendOutputs(c, true)
}
