package main

import (
	"errors"
	"net/url"
	"strings"
)

// webURL accepts only web addresses. Anything else handed to the shell could
// launch a program or a file.
func webURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.Contains(u.Host, ".") ||
		strings.ContainsAny(s, " \t\r\n\"") {
		return "", errors.New("That doesn't look like a web link.")
	}
	return u.String(), nil
}
