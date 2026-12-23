package auth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestStartDeviceFlow_PlainHTTPRegistry(t *testing.T) {
	tests := []struct {
		name         string
		authConfig   string
		wantDisabled bool
	}{
		{"refused when the registry uses auth", `{"enabled":true,"issuer_url":"https://idp.invalid","client_id":"c"}`, false},
		{"no login needed when auth is off", `{"enabled":false}`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original := httpClient
			t.Cleanup(func() { httpClient = original })
			httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "registry.invalid" {
					t.Errorf("contacted %s", r.URL)
					return nil, errors.New("unexpected request")
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tt.authConfig)), Request: r}, nil
			})}

			_, err := StartDeviceFlow(context.Background(), "http://registry.invalid")

			if tt.wantDisabled {
				if !errors.Is(err, ErrAuthDisabled) {
					t.Errorf("want ErrAuthDisabled, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "use https") {
				t.Errorf("want an error asking for https, got %v", err)
			}
		})
	}
}
