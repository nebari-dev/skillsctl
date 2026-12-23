package auth

import (
	"net/url"
	"testing"
)

func TestOrigin(t *testing.T) {
	tests := []struct {
		name, in, want string
		wantErr        bool
	}{
		{name: "path and trailing slash dropped", in: "https://skills.example.com/registry/", want: "https://skills.example.com"},
		{name: "case folded", in: "HTTPS://Skills.Example.com", want: "https://skills.example.com"},
		{name: "default https port", in: "https://skills.example.com:443", want: "https://skills.example.com"},
		{name: "default http port", in: "http://localhost:80", want: "http://localhost"},
		{name: "other port kept", in: "https://skills.example.com:8443", want: "https://skills.example.com:8443"},
		{name: "port of the other scheme kept", in: "http://localhost:443", want: "http://localhost:443"},
		{name: "ipv6", in: "http://[::1]:8080", want: "http://[::1]:8080"},
		{name: "ipv6 without port", in: "http://[::1]", want: "http://[::1]"},
		{name: "userinfo is not the host", in: "https://skills.example.com@evil.example", want: "https://evil.example"},
		{name: "look-alike letter is a different host", in: "https://sk\u0130lls.example.com", want: "https://sk\u0130lls.example.com"},
		{name: "escaped look-alike letter", in: "https://sk%C4%B0lls.example.com", want: "https://sk\u0130lls.example.com"},
		{name: "no scheme", in: "skills.example.com", wantErr: true},
		{name: "other scheme", in: "ftp://skills.example.com", wantErr: true},
		{name: "empty", in: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Origin(tt.in)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("Origin(%q) = %q, %v; want %q, error %v", tt.in, got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestRequireSecure(t *testing.T) {
	tests := []struct {
		in string
		ok bool
	}{
		{"https://skills.example.com", true},
		{"http://localhost:8080", true},
		{"http://127.0.0.1:8080", true},
		{"http://[::1]:8080", true},
		{"http://LOCALHOST:8080", false},
		{"http://skills.example.com", false},
		{"http://10.0.0.5", false},
		{"http://localhost.evil.example", false},
		{"http://127.0.0.1.evil.example", false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			u, err := url.Parse(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if err := requireSecure(u); (err == nil) != tt.ok {
				t.Errorf("requireSecure(%q) = %v, want ok = %v", tt.in, err, tt.ok)
			}
		})
	}
}
