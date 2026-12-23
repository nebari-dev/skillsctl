package auth

import (
	"net/http"

	"connectrpc.com/connect"
)

// RequireToken checks the bearer token before next reads the request body.
// Interceptors run after connect has read and decompressed the body, which is
// too late to protect the server from clients that have no token. If validator
// is nil (local dev mode), all requests pass.
func RequireToken(v TokenValidator, next http.Handler) http.Handler {
	if v == nil {
		return next
	}
	errorWriter := connect.NewErrorWriter()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, err := authenticate(r.Context(), v, r.Header)
		if err != nil {
			if !errorWriter.IsSupported(r) {
				http.Error(w, err.Message(), http.StatusUnauthorized)
				return
			}
			_ = errorWriter.Write(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithClaims(r.Context(), claims)))
	})
}
