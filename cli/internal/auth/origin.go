package auth

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Origin returns the scheme, host and port of a URL in one canonical form, so
// that two URLs on the same server compare equal.
func Origin(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("invalid URL: %w", err)
	}
	return originOf(u)
}

func originOf(u *url.URL) (string, error) {
	scheme := strings.ToLower(u.Scheme)
	host := lowerASCII(u.Hostname())
	if (scheme != "http" && scheme != "https") || host == "" {
		return "", fmt.Errorf("invalid URL %q: want http(s)://host", u.Redacted())
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return scheme + "://" + net.JoinHostPort(host, port), nil
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return scheme + "://" + host, nil
}

// lowerASCII leaves other letters alone. strings.ToLower turns U+0130 into a
// plain i, which would make a different domain look like the registry.
func lowerASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// CheckTokenDestination reports whether a token that belongs to the registry at
// origin may be sent to u.
func CheckTokenDestination(origin string, u *url.URL) error {
	dest, err := originOf(u)
	if err != nil {
		return err
	}
	if dest != origin {
		return fmt.Errorf("%s redirected to %s, and your login is not sent to other hosts. If the registry has moved, update api_url and log in again", origin, dest)
	}
	return requireSecure(u)
}

// requireSecure rejects URLs that would expose a token to the network. Plain
// HTTP is only accepted when it does not leave this machine.
func requireSecure(u *url.URL) error {
	if strings.EqualFold(u.Scheme, "https") {
		return nil
	}
	host := u.Hostname()
	// Only this spelling: net/http sends LOCALHOST through a configured proxy.
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("refusing to send your login to %s over plain http: use https", u.Host)
}
