package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestValidateDoesNotWaitForAHungProvider(t *testing.T) {
	old := providerTimeout
	providerTimeout = 100 * time.Millisecond
	t.Cleanup(func() { providerTimeout = old })

	release := make(chan struct{})
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) }) // runs first, so that Close can finish
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"issuer": srv.URL, "jwks_uri": srv.URL + "/jwks"})
	})
	mux.HandleFunc("/jwks", func(http.ResponseWriter, *http.Request) { <-release })

	v, err := NewValidator(context.Background(), Config{IssuerURL: srv.URL, ClientID: "c"})
	if err != nil {
		t.Fatal(err)
	}
	encode := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	token := encode(`{"alg":"RS256","kid":"unknown"}`) + "." + encode(`{"iss":"`+srv.URL+`","aud":"c","exp":4102444800}`) + "." + encode("sig")

	done := make(chan error, 1)
	go func() {
		_, err := v.Validate(context.Background(), token)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("the token was accepted")
		}
	case <-time.After(5 * time.Second):
		t.Error("still waiting for the provider")
	}
}
