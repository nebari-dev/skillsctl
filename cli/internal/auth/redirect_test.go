package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginRequestsStayOnTheirOrigin(t *testing.T) {
	tests := []struct {
		name string
		send func(endpoint string) error
	}{
		{"refresh token", func(endpoint string) error {
			_, err := RefreshIDToken(context.Background(), &CachedToken{RefreshToken: "secret", TokenEndpoint: endpoint, ClientID: "c"})
			return err
		}},
		{"device code", func(endpoint string) error {
			_, err := pollToken(context.Background(), endpoint, "c", "secret")
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reached := false
			other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
			defer other.Close()
			idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
			}))
			defer idp.Close()

			err := tt.send(idp.URL)
			if err == nil || !strings.Contains(err.Error(), other.URL) {
				t.Errorf("error should name the redirect target %s, got %v", other.URL, err)
			}
			if reached {
				t.Error("the request was sent to the other host")
			}
		})
	}
}
